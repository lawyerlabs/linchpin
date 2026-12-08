package tenant

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lawyerlabs/linchpin/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

var slugRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*[a-z0-9]$`)

// slugSeparatorRegex collapses every run of non-slug characters from a firm name.
var slugSeparatorRegex = regexp.MustCompile(`[^a-z0-9]+`)

// maxFirmNameRunes mirrors the onboarding wizard's workspace name limit (120).
const maxFirmNameRunes = 120

const defaultPasswordHashCost = 12

// ServiceOption customizes tenant service behavior.
type ServiceOption func(*Service)

// WithPasswordHashCost overrides the bcrypt cost used when hashing new passwords.
// Production constructors use cost 12 by default; tests can use bcrypt.MinCost.
func WithPasswordHashCost(cost int) ServiceOption {
	return func(s *Service) {
		if cost < bcrypt.MinCost {
			cost = bcrypt.MinCost
		}
		if cost > bcrypt.MaxCost {
			cost = bcrypt.MaxCost
		}
		s.passwordHashCost = cost
	}
}

// Service provides tenant management operations
type Service struct {
	repo             Repository
	passwordHashCost int
}

// NewService creates a new tenant service with an ORM-backed repository.
func NewService(db *pgxpool.Pool, opts ...ServiceOption) *Service {
	return NewServiceWithRepository(NewRepository(db), opts...)
}

// NewServiceWithRepository creates a new tenant service with a custom repository (for testing)
func NewServiceWithRepository(repo Repository, opts ...ServiceOption) *Service {
	s := &Service{
		repo:             repo,
		passwordHashCost: defaultPasswordHashCost,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// CreateTenant creates a new tenant with its schema
func (s *Service) CreateTenant(ctx context.Context, req *CreateTenantRequest) (*Tenant, error) {
	tenant, settingsJSON, err := buildTenant(req, uuid.New().String())
	if err != nil {
		return nil, err
	}

	if err := s.repo.CreateTenant(ctx, tenant, settingsJSON, req.OwnerID, req.OnlyFirm); err != nil {
		return nil, err
	}

	return tenant, nil
}

// CreateFirstOwner creates the installation's first account and its firm in one
// transaction. It returns ErrRegistrationClosed once any active user exists.
func (s *Service) CreateFirstOwner(ctx context.Context, req *CreateFirstOwnerRequest) (*User, *Tenant, error) {
	firmName := strings.TrimSpace(req.FirmName)
	if firmName == "" {
		return nil, nil, fmt.Errorf("%w: firm name is required", ErrInvalidFirstOwner)
	}
	// Matches the onboarding wizard's workspace-name cap and tenants.name varchar(255) headroom.
	if utf8.RuneCountInString(firmName) > maxFirmNameRunes {
		return nil, nil, fmt.Errorf("%w: firm name must be %d characters or fewer", ErrInvalidFirstOwner, maxFirmNameRunes)
	}

	user, err := s.buildUser(&req.CreateUserRequest)
	if err != nil {
		return nil, nil, err
	}

	tenantID := uuid.New().String()
	tenant, settingsJSON, err := buildTenant(&CreateTenantRequest{
		Name:    firmName,
		Slug:    firstOwnerSlug(firmName, tenantID),
		OwnerID: user.ID,
	}, tenantID)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrInvalidFirstOwner, err)
	}

	if err := s.repo.CreateFirstOwner(ctx, user, tenant, settingsJSON); err != nil {
		if err == ErrEmailExists {
			return nil, nil, fmt.Errorf("%w: email already exists", ErrInvalidFirstOwner)
		}
		return nil, nil, err
	}

	return user, tenant, nil
}

// firstOwnerSlug derives a valid slug from the firm name. Names that normalize
// to fewer than 3 characters (for example, non-ASCII names) fall back to the tenant ID.
func firstOwnerSlug(firmName, tenantID string) string {
	slug := strings.Trim(slugSeparatorRegex.ReplaceAllString(strings.ToLower(firmName), "-"), "-")
	if len(slug) > 50 {
		slug = strings.Trim(slug[:50], "-")
	}
	if len(slug) < 3 {
		return "firm-" + tenantID[:8]
	}
	return slug
}

// buildTenant validates the request and prepares the tenant record and its settings JSON.
func buildTenant(req *CreateTenantRequest, tenantID string) (*Tenant, []byte, error) {
	// Validate slug
	if len(req.Slug) < 3 || len(req.Slug) > 50 {
		return nil, nil, fmt.Errorf("slug must be between 3 and 50 characters")
	}
	if !slugRegex.MatchString(req.Slug) {
		return nil, nil, fmt.Errorf("slug must contain only lowercase letters, numbers, and hyphens")
	}

	schemaName := fmt.Sprintf("tenant_%s", strings.ReplaceAll(req.Slug, "-", "_"))

	settings := DefaultSettings()
	if req.Settings != nil {
		settings = *req.Settings
		settings.ChatAgents, settings.AIEnabled, settings.FinanceAssistantProvider = nil, nil, false
	}
	practice := practicePatch(&settings)
	settings.PracticeAreas, settings.ClientsServed = nil, nil
	if err := applyPractice(&settings, practice); err != nil {
		return nil, nil, err
	}

	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal settings: %w", err)
	}

	tenant := &Tenant{
		ID:         tenantID,
		Name:       req.Name,
		Slug:       req.Slug,
		SchemaName: schemaName,
		Settings:   settings,
		IsActive:   true,
		Vertical:   req.Vertical,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	return tenant, settingsJSON, nil
}

// GetTenant retrieves a tenant by ID
func (s *Service) GetTenant(ctx context.Context, tenantID string) (*Tenant, error) {
	tenant, err := s.repo.GetTenant(ctx, tenantID)
	if err == ErrTenantNotFound {
		return nil, fmt.Errorf("tenant not found: %s", tenantID)
	}
	return tenant, err
}

// GetTenantBySlug retrieves a tenant by slug
func (s *Service) GetTenantBySlug(ctx context.Context, slug string) (*Tenant, error) {
	tenant, err := s.repo.GetTenantBySlug(ctx, slug)
	if err == ErrTenantNotFound {
		return nil, fmt.Errorf("tenant not found: %s", slug)
	}
	return tenant, err
}

func (s *Service) SetChatAgent(ctx context.Context, tenantID, agentID string, enabled bool) (*Tenant, error) {
	if err := s.repo.SetChatAgent(ctx, tenantID, agentID, enabled); err != nil {
		return nil, err
	}
	return s.GetTenant(ctx, tenantID)
}

// SetAIEnabled turns AI on or off for the whole workspace.
func (s *Service) SetAIEnabled(ctx context.Context, tenantID string, enabled bool) (*Tenant, error) {
	if err := s.repo.SetAIEnabled(ctx, tenantID, enabled); err != nil {
		return nil, err
	}
	return s.GetTenant(ctx, tenantID)
}

// SetFinanceAssistantProvider records the change and consent audit as one operation.
func (s *Service) SetFinanceAssistantProvider(ctx context.Context, tenantID, actorID string, enabled bool) (*Tenant, error) {
	return s.repo.SetFinanceAssistantProvider(ctx, enabled, &TenantAuditEvent{
		ID: uuid.NewString(), TenantID: tenantID, ActorUserID: actorID,
		Action: AuditActionTenantUpdated, TargetType: AuditTargetTenant, TargetID: tenantID,
		Metadata: map[string]string{"finance_assistant_provider": fmt.Sprint(enabled)}, CreatedAt: time.Now(),
	})
}

// UpdatePracticeProfile applies a partial update to the firm name, vertical and settings.
func (s *Service) UpdatePracticeProfile(ctx context.Context, tenantID string, req *UpdateTenantRequest) (*Tenant, error) {
	patch := map[string]any{}
	if v := req.Settings; v != nil {
		patch = practicePatch(v)
		current, err := s.GetTenant(ctx, tenantID)
		if err != nil {
			return nil, err
		}
		if err := applyPractice(&current.Settings, patch); err != nil {
			return nil, err
		}
		for key, value := range map[string]string{
			"country_code": strings.ToUpper(strings.TrimSpace(v.CountryCode)), "timezone": v.Timezone,
			"date_format": v.DateFormat, "reg_code": v.RegCode, "address": v.Address,
			"email": v.Email, "phone": v.Phone, "logo": v.Logo,
		} {
			if value != "" {
				patch[key] = value
			}
		}
	}
	if err := s.repo.UpdatePracticeProfile(ctx, tenantID, req.Name, req.Vertical, patch); err != nil {
		return nil, err
	}
	return s.GetTenant(ctx, tenantID)
}

// ListUserTenants retrieves all tenants a user belongs to
func (s *Service) ListUserTenants(ctx context.Context, userID string) ([]TenantMembership, error) {
	return s.repo.ListUserTenants(ctx, userID)
}

// CompleteOnboarding marks the tenant's onboarding as completed
func (s *Service) CompleteOnboarding(ctx context.Context, tenantID string) error {
	return s.repo.CompleteOnboarding(ctx, tenantID)
}

// RecordTenantAuditEvent records a tenant administration audit event.
func (s *Service) RecordTenantAuditEvent(ctx context.Context, event *TenantAuditEvent) error {
	if event == nil {
		return fmt.Errorf("audit event is required")
	}
	if event.TenantID == "" {
		return fmt.Errorf("tenant_id is required")
	}
	if event.Action == "" {
		return fmt.Errorf("action is required")
	}
	if event.TargetType == "" {
		return fmt.Errorf("target_type is required")
	}
	if event.TargetID == "" {
		return fmt.Errorf("target_id is required")
	}
	if event.ID == "" {
		event.ID = uuid.New().String()
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now()
	}
	if event.Metadata == nil {
		event.Metadata = map[string]string{}
	}
	return s.repo.CreateTenantAuditEvent(ctx, event)
}

// ListTenantAuditEvents returns recent tenant administration audit events.
func (s *Service) ListTenantAuditEvents(ctx context.Context, tenantID string, limit int) ([]TenantAuditEvent, error) {
	return s.repo.ListTenantAuditEvents(ctx, tenantID, limit)
}

// AddUserToTenant adds a user to a tenant with a specified role
func (s *Service) AddUserToTenant(ctx context.Context, tenantID, userID, role string) error {
	return s.repo.AddUserToTenant(ctx, tenantID, userID, role)
}

// RemoveUserFromTenant removes a user from a tenant
func (s *Service) RemoveUserFromTenant(ctx context.Context, tenantID, userID string) error {
	err := s.repo.RemoveUserFromTenant(ctx, tenantID, userID)
	if err == ErrUserNotInTenant {
		return fmt.Errorf("user not found in tenant")
	}
	return err
}

// GetUserRole returns the user's role in a tenant
func (s *Service) GetUserRole(ctx context.Context, tenantID, userID string) (string, error) {
	role, err := s.repo.GetUserRole(ctx, tenantID, userID)
	if err == ErrUserNotInTenant {
		return "", fmt.Errorf("user not member of tenant")
	}
	return role, err
}

// GetTenantUser retrieves one tenant membership, including inactive memberships.
func (s *Service) GetTenantUser(ctx context.Context, tenantID, userID string) (*TenantUser, error) {
	membership, err := s.repo.GetTenantUser(ctx, tenantID, userID)
	if err == ErrUserNotInTenant {
		return nil, fmt.Errorf("user not member of tenant")
	}
	return membership, err
}

// CreateUser creates a new user
func (s *Service) CreateUser(ctx context.Context, req *CreateUserRequest) (*User, error) {
	return s.createUser(ctx, req, s.repo.CreateUser)
}

// CreateFirstUser creates the installation's first account. It returns
// ErrRegistrationClosed once any active user exists.
func (s *Service) CreateFirstUser(ctx context.Context, req *CreateUserRequest) (*User, error) {
	return s.createUser(ctx, req, s.repo.CreateFirstUser)
}

// HasUsers reports whether any active (sign-in capable) account exists.
func (s *Service) HasUsers(ctx context.Context) (bool, error) {
	return s.repo.HasUsers(ctx)
}

// buildUser hashes the password and prepares the user record without persisting it.
func (s *Service) buildUser(req *CreateUserRequest) (*User, error) {
	hash, err := s.hashPassword(req.Password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	return &User{
		ID:           uuid.New().String(),
		Email:        strings.ToLower(strings.TrimSpace(req.Email)),
		PasswordHash: string(hash),
		Name:         req.Name,
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}, nil
}

func (s *Service) createUser(ctx context.Context, req *CreateUserRequest, create func(context.Context, *User) error) (*User, error) {
	user, err := s.buildUser(req)
	if err != nil {
		return nil, err
	}

	if err := create(ctx, user); err != nil {
		if err == ErrEmailExists {
			return nil, fmt.Errorf("email already exists")
		}
		return nil, err
	}

	return user, nil
}

// GetUserByEmail retrieves a user by email
func (s *Service) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	user, err := s.repo.GetUserByEmail(ctx, email)
	if err == ErrUserNotFound {
		return nil, fmt.Errorf("user not found")
	}
	return user, err
}

// GetUserByID retrieves a user by ID
func (s *Service) GetUserByID(ctx context.Context, userID string) (*User, error) {
	user, err := s.repo.GetUserByID(ctx, userID)
	if err == ErrUserNotFound {
		return nil, fmt.Errorf("user not found")
	}
	return user, err
}

// ValidatePassword checks if the provided password matches the user's hash
func (s *Service) ValidatePassword(user *User, password string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
	return err == nil
}

func (s *Service) hashPassword(password string) ([]byte, error) {
	cost := s.passwordHashCost
	if cost == 0 {
		cost = defaultPasswordHashCost
	}
	return bcrypt.GenerateFromPassword([]byte(password), cost)
}

// ChangeUserPassword verifies the current password and stores a new password hash.
func (s *Service) ChangeUserPassword(ctx context.Context, userID, currentPassword, newPassword string) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("user ID is required")
	}
	if currentPassword == "" || newPassword == "" {
		return fmt.Errorf("current password and new password are required")
	}
	if len(newPassword) < 8 {
		return fmt.Errorf("new password must be at least 8 characters")
	}

	user, err := s.repo.GetUserByID(ctx, userID)
	if err == ErrUserNotFound {
		return fmt.Errorf("user not found")
	}
	if err != nil {
		return err
	}
	if !user.IsActive {
		return fmt.Errorf("account is disabled")
	}
	if !s.ValidatePassword(user, currentPassword) {
		return fmt.Errorf("current password is incorrect")
	}
	if s.ValidatePassword(user, newPassword) {
		return fmt.Errorf("new password must be different from current password")
	}

	hash, err := s.hashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	updatedAt := time.Now()
	if err := s.repo.UpdateUserPassword(ctx, userID, string(hash), updatedAt); err != nil {
		if err == ErrUserNotFound {
			return fmt.Errorf("user not found")
		}
		return err
	}
	return nil
}

// DeleteTenant deletes a tenant and its schema (use with caution)
func (s *Service) DeleteTenant(ctx context.Context, tenantID string) error {
	tenant, err := s.GetTenant(ctx, tenantID)
	if err != nil {
		return err
	}

	return s.repo.DeleteTenant(ctx, tenantID, tenant.SchemaName)
}

// CreateInvitation creates a new user invitation
func (s *Service) CreateInvitation(ctx context.Context, tenantID, invitedByUserID string, req *CreateInvitationRequest) (*UserInvitation, error) {
	// Validate role
	if !IsValidRole(req.Role) {
		return nil, fmt.Errorf("invalid role: %s", req.Role)
	}

	// Normalize email
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" {
		return nil, fmt.Errorf("email is required")
	}

	// Check if user is already a member
	exists, err := s.repo.CheckUserIsMember(ctx, tenantID, email)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("user is already a member of this organization")
	}

	// Generate invitation token
	token := uuid.New().String()
	expiresAt := time.Now().Add(7 * 24 * time.Hour) // 7 days

	inv := &UserInvitation{
		ID:        uuid.New().String(),
		TenantID:  tenantID,
		Email:     email,
		Role:      req.Role,
		InvitedBy: invitedByUserID,
		Token:     token,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now(),
	}

	if err := s.repo.CreateInvitation(ctx, inv); err != nil {
		return nil, err
	}

	return inv, nil
}

// GetInvitationByToken retrieves an invitation by its token
func (s *Service) GetInvitationByToken(ctx context.Context, token string) (*UserInvitation, error) {
	inv, err := s.repo.GetInvitationByToken(ctx, token)
	if err == ErrInvitationNotFound {
		return nil, fmt.Errorf("invitation not found")
	}
	if err != nil {
		return nil, err
	}

	if inv.AcceptedAt != nil {
		return nil, fmt.Errorf("invitation already accepted")
	}
	if time.Now().After(inv.ExpiresAt) {
		return nil, fmt.Errorf("invitation expired")
	}

	return inv, nil
}

// AcceptInvitation accepts an invitation and adds the user to the tenant
func (s *Service) AcceptInvitation(ctx context.Context, req *AcceptInvitationRequest) (*TenantMembership, error) {
	inv, err := s.GetInvitationByToken(ctx, req.Token)
	if err != nil {
		return nil, err
	}

	// Check if user exists
	existingUser, err := s.repo.GetUserByEmail(ctx, inv.Email)
	var userID string
	createUser := false

	if err == ErrUserNotFound {
		// New user - need password and name
		if req.Password == "" || req.Name == "" {
			return nil, fmt.Errorf("password and name are required for new users")
		}
		if len(req.Password) < 8 {
			return nil, fmt.Errorf("password must be at least 8 characters")
		}
		userID = uuid.New().String()
		createUser = true
	} else if err != nil {
		return nil, fmt.Errorf("check user: %w", err)
	} else {
		userID = existingUser.ID
	}

	// Hash password if creating user
	var passwordHash string
	if createUser {
		hash, hashErr := s.hashPassword(req.Password)
		if hashErr != nil {
			return nil, fmt.Errorf("hash password: %w", hashErr)
		}
		passwordHash = string(hash)
	}

	if err := s.repo.AcceptInvitation(ctx, inv, userID, passwordHash, req.Name, createUser); err != nil {
		return nil, err
	}

	// Get the tenant for the response
	tenant, err := s.GetTenant(ctx, inv.TenantID)
	if err != nil {
		return nil, fmt.Errorf("get tenant: %w", err)
	}

	return &TenantMembership{
		Tenant:    *tenant,
		Role:      inv.Role,
		IsDefault: false,
	}, nil
}

// ListInvitations lists pending invitations for a tenant
func (s *Service) ListInvitations(ctx context.Context, tenantID string) ([]UserInvitation, error) {
	return s.repo.ListInvitations(ctx, tenantID)
}

// RevokeInvitation revokes a pending invitation
func (s *Service) RevokeInvitation(ctx context.Context, tenantID, invitationID string) error {
	return s.repo.RevokeInvitation(ctx, tenantID, invitationID)
}

// RemoveTenantUser removes a user from a tenant
func (s *Service) RemoveTenantUser(ctx context.Context, tenantID, userID string) error {
	// Check if user is owner
	role, err := s.repo.GetUserRole(ctx, tenantID, userID)
	if err == ErrUserNotInTenant {
		return fmt.Errorf("user not found in tenant")
	}
	if err != nil {
		return fmt.Errorf("check user role: %w", err)
	}
	if role == auth.RoleAgent {
		return ErrAgentMembership
	}
	if role == RoleOwner {
		return fmt.Errorf("cannot remove owner from tenant")
	}

	return s.repo.RemoveTenantUser(ctx, tenantID, userID)
}

// UpdateTenantUserRole updates a user's role in a tenant
func (s *Service) UpdateTenantUserRole(ctx context.Context, tenantID, userID, newRole string) error {
	if !IsValidRole(newRole) {
		return fmt.Errorf("invalid role: %s", newRole)
	}

	// Check current role
	currentRole, err := s.repo.GetUserRole(ctx, tenantID, userID)
	if err == ErrUserNotInTenant {
		return fmt.Errorf("user not found in tenant")
	}
	if err != nil {
		return fmt.Errorf("check current role: %w", err)
	}
	if currentRole == auth.RoleAgent {
		return ErrAgentMembership
	}
	if currentRole == RoleOwner && newRole != RoleOwner {
		return fmt.Errorf("cannot change owner role")
	}

	return s.repo.UpdateTenantUserRole(ctx, tenantID, userID, newRole)
}

// SetTenantUserActive suspends or restores a user's membership in one tenant.
func (s *Service) SetTenantUserActive(ctx context.Context, tenantID, userID string, active bool) error {
	membership, err := s.repo.GetTenantUser(ctx, tenantID, userID)
	if err == ErrUserNotInTenant {
		return fmt.Errorf("user not found in tenant")
	}
	if err != nil {
		return fmt.Errorf("check current membership: %w", err)
	}
	if membership.Role == auth.RoleAgent {
		return ErrAgentMembership
	}
	if membership.Role == RoleOwner {
		return fmt.Errorf("cannot change owner membership status")
	}
	if membership.IsActive == active {
		return nil
	}
	return s.repo.SetTenantUserActive(ctx, tenantID, userID, active)
}

// ListTenantUsers lists all users in a tenant
func (s *Service) ListTenantUsers(ctx context.Context, tenantID string) ([]TenantUser, error) {
	return s.repo.ListTenantUsers(ctx, tenantID)
}
