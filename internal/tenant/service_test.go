package tenant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

// =============================================================================
// Mock Repository
// =============================================================================

type MockRepository struct {
	tenants     map[string]*Tenant
	users       map[string]*User
	tenantUsers map[string][]TenantUser
	invitations map[string]*UserInvitation
	auditEvents map[string][]TenantAuditEvent

	// Error injection
	createTenantErr         error
	createFirstOwnerErr     error
	getTenantErr            error
	getTenantBySlugErr      error
	updateTenantErr         error
	deleteTenantErr         error
	completeOnboardingErr   error
	addUserToTenantErr      error
	removeUserFromTenantErr error
	getUserRoleErr          error
	getTenantUserErr        error
	listUserTenantsErr      error
	listTenantUsersErr      error
	updateTenantUserRoleErr error
	removeTenantUserErr     error
	createUserErr           error
	getUserByEmailErr       error
	getUserByIDErr          error
	updateUserPasswordErr   error
	createInvitationErr     error
	getInvitationByTokenErr error
	acceptInvitationErr     error
	listInvitationsErr      error
	createAuditEventErr     error
	listAuditEventsErr      error
	revokeInvitationErr     error
	checkUserIsMemberErr    error
	userIsMember            bool
}

func NewMockRepository() *MockRepository {
	return &MockRepository{
		tenants:     make(map[string]*Tenant),
		users:       make(map[string]*User),
		tenantUsers: make(map[string][]TenantUser),
		invitations: make(map[string]*UserInvitation),
		auditEvents: make(map[string][]TenantAuditEvent),
	}
}

func newTestServiceWithRepository(repo Repository) *Service {
	return NewServiceWithRepository(repo, WithPasswordHashCost(bcrypt.MinCost))
}

func (m *MockRepository) CreateTenant(ctx context.Context, tenant *Tenant, settingsJSON []byte, ownerID string, onlyFirm bool) error {
	if m.createTenantErr != nil {
		return m.createTenantErr
	}
	if onlyFirm && len(m.tenants) > 0 {
		return ErrFirmExists
	}
	m.tenants[tenant.ID] = tenant
	if ownerID != "" {
		m.tenantUsers[tenant.ID] = append(m.tenantUsers[tenant.ID], TenantUser{
			TenantID:  tenant.ID,
			UserID:    ownerID,
			Role:      RoleOwner,
			IsDefault: true,
			IsActive:  true,
			CreatedAt: time.Now(),
		})
	}
	return nil
}

func (m *MockRepository) GetTenant(ctx context.Context, tenantID string) (*Tenant, error) {
	if m.getTenantErr != nil {
		return nil, m.getTenantErr
	}
	t, ok := m.tenants[tenantID]
	if !ok {
		return nil, ErrTenantNotFound
	}
	return t, nil
}

func (m *MockRepository) GetTenantBySlug(ctx context.Context, slug string) (*Tenant, error) {
	if m.getTenantBySlugErr != nil {
		return nil, m.getTenantBySlugErr
	}
	for _, t := range m.tenants {
		if t.Slug == slug {
			return t, nil
		}
	}
	return nil, ErrTenantNotFound
}

func (m *MockRepository) SetAIEnabled(_ context.Context, tenantID string, enabled bool) error {
	t, ok := m.tenants[tenantID]
	if !ok {
		return ErrTenantNotFound
	}
	t.Settings.AIEnabled = &enabled
	return nil
}

func (m *MockRepository) SetFinanceAssistantProvider(ctx context.Context, enabled bool, event *TenantAuditEvent) (*Tenant, error) {
	t, ok := m.tenants[event.TenantID]
	if !ok {
		return nil, ErrTenantNotFound
	}
	if err := m.CreateTenantAuditEvent(ctx, event); err != nil {
		return nil, err
	}
	t.Settings.FinanceAssistantProvider = enabled
	return t, nil
}

func (m *MockRepository) SetChatAgent(_ context.Context, tenantID, agentID string, enabled bool) error {
	t, ok := m.tenants[tenantID]
	if !ok {
		return ErrTenantNotFound
	}
	if t.Settings.ChatAgents == nil {
		t.Settings.ChatAgents = make(map[string]bool)
	}
	t.Settings.ChatAgents[agentID] = enabled
	return nil
}

func (m *MockRepository) UpdatePracticeProfile(ctx context.Context, tenantID string, name, vertical *string, settings map[string]any) error {
	t := m.tenants[tenantID]
	if t == nil {
		return ErrTenantNotFound
	}
	if name != nil && *name != "" {
		t.Name = *name
	}
	if vertical != nil {
		t.Vertical = vertical
	}
	patch, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	return json.Unmarshal(patch, &t.Settings)
}

func (m *MockRepository) UpdateTenant(ctx context.Context, tenantID, name string, vertical *string, settingsJSON []byte, updatedAt time.Time) error {
	if m.updateTenantErr != nil {
		return m.updateTenantErr
	}
	t, ok := m.tenants[tenantID]
	if ok {
		t.Name = name
		t.UpdatedAt = updatedAt
		if len(settingsJSON) > 0 {
			var settings TenantSettings
			if err := json.Unmarshal(settingsJSON, &settings); err != nil {
				return err
			}
			t.Settings = settings
		}
	}
	return nil
}

func (m *MockRepository) DeleteTenant(ctx context.Context, tenantID, schemaName string) error {
	if m.deleteTenantErr != nil {
		return m.deleteTenantErr
	}
	delete(m.tenants, tenantID)
	delete(m.tenantUsers, tenantID)
	return nil
}

func (m *MockRepository) CompleteOnboarding(ctx context.Context, tenantID string) error {
	if m.completeOnboardingErr != nil {
		return m.completeOnboardingErr
	}
	if t, ok := m.tenants[tenantID]; ok {
		t.OnboardingCompleted = true
	}
	return nil
}

func (m *MockRepository) CreateTenantAuditEvent(ctx context.Context, event *TenantAuditEvent) error {
	if m.createAuditEventErr != nil {
		return m.createAuditEventErr
	}
	m.auditEvents[event.TenantID] = append([]TenantAuditEvent{*event}, m.auditEvents[event.TenantID]...)
	return nil
}

func (m *MockRepository) ListTenantAuditEvents(ctx context.Context, tenantID string, limit int) ([]TenantAuditEvent, error) {
	if m.listAuditEventsErr != nil {
		return nil, m.listAuditEventsErr
	}
	events := append([]TenantAuditEvent(nil), m.auditEvents[tenantID]...)
	if limit > 0 && len(events) > limit {
		events = events[:limit]
	}
	return events, nil
}

func (m *MockRepository) AddUserToTenant(ctx context.Context, tenantID, userID, role string) error {
	if m.addUserToTenantErr != nil {
		return m.addUserToTenantErr
	}
	m.tenantUsers[tenantID] = append(m.tenantUsers[tenantID], TenantUser{
		TenantID:  tenantID,
		UserID:    userID,
		Role:      role,
		IsDefault: false,
		IsActive:  true,
		CreatedAt: time.Now(),
	})
	return nil
}

func (m *MockRepository) RemoveUserFromTenant(ctx context.Context, tenantID, userID string) error {
	if m.removeUserFromTenantErr != nil {
		return m.removeUserFromTenantErr
	}
	users := m.tenantUsers[tenantID]
	for i, u := range users {
		if u.UserID == userID {
			m.tenantUsers[tenantID] = append(users[:i], users[i+1:]...)
			return nil
		}
	}
	return ErrUserNotInTenant
}

func (m *MockRepository) GetUserRole(ctx context.Context, tenantID, userID string) (string, error) {
	if m.getUserRoleErr != nil {
		return "", m.getUserRoleErr
	}
	for _, u := range m.tenantUsers[tenantID] {
		if u.UserID == userID {
			if !u.IsActive && !u.CreatedAt.IsZero() {
				return "", ErrUserNotInTenant
			}
			return u.Role, nil
		}
	}
	return "", ErrUserNotInTenant
}

func (m *MockRepository) GetTenantUser(ctx context.Context, tenantID, userID string) (*TenantUser, error) {
	if m.getTenantUserErr != nil {
		return nil, m.getTenantUserErr
	}
	for _, u := range m.tenantUsers[tenantID] {
		if u.UserID == userID {
			user := u
			return &user, nil
		}
	}
	return nil, ErrUserNotInTenant
}

func (m *MockRepository) ListUserTenants(ctx context.Context, userID string) ([]TenantMembership, error) {
	if m.listUserTenantsErr != nil {
		return nil, m.listUserTenantsErr
	}
	var memberships []TenantMembership
	for tenantID, users := range m.tenantUsers {
		for _, u := range users {
			if u.UserID == userID {
				if !u.IsActive && !u.CreatedAt.IsZero() {
					continue
				}
				if t, ok := m.tenants[tenantID]; ok {
					memberships = append(memberships, TenantMembership{
						Tenant:    *t,
						Role:      u.Role,
						IsDefault: u.IsDefault,
					})
				}
			}
		}
	}
	return memberships, nil
}

func (m *MockRepository) ListTenantUsers(ctx context.Context, tenantID string) ([]TenantUser, error) {
	if m.listTenantUsersErr != nil {
		return nil, m.listTenantUsersErr
	}
	return m.tenantUsers[tenantID], nil
}

func (m *MockRepository) UpdateTenantUserRole(ctx context.Context, tenantID, userID, newRole string) error {
	if m.updateTenantUserRoleErr != nil {
		return m.updateTenantUserRoleErr
	}
	for i := range m.tenantUsers[tenantID] {
		if m.tenantUsers[tenantID][i].UserID == userID {
			m.tenantUsers[tenantID][i].Role = newRole
			return nil
		}
	}
	return nil
}

func (m *MockRepository) SetTenantUserActive(ctx context.Context, tenantID, userID string, active bool) error {
	for i := range m.tenantUsers[tenantID] {
		if m.tenantUsers[tenantID][i].UserID == userID {
			m.tenantUsers[tenantID][i].IsActive = active
			return nil
		}
	}
	return ErrUserNotInTenant
}

func (m *MockRepository) RemoveTenantUser(ctx context.Context, tenantID, userID string) error {
	if m.removeTenantUserErr != nil {
		return m.removeTenantUserErr
	}
	users := m.tenantUsers[tenantID]
	for i, u := range users {
		if u.UserID == userID {
			m.tenantUsers[tenantID] = append(users[:i], users[i+1:]...)
			return nil
		}
	}
	return nil
}

func (m *MockRepository) CreateFirstUser(ctx context.Context, user *User) error {
	if len(m.users) > 0 {
		return ErrRegistrationClosed
	}
	return m.CreateUser(ctx, user)
}

func (m *MockRepository) CreateFirstOwner(ctx context.Context, user *User, tenant *Tenant, settingsJSON []byte) error {
	if len(m.users) > 0 {
		return ErrRegistrationClosed
	}
	if len(m.tenants) > 0 {
		return ErrFirmExists
	}
	if m.createFirstOwnerErr != nil {
		return m.createFirstOwnerErr
	}
	// Mirror the transactional write: the user and tenant are committed together or not at all.
	if err := m.CreateTenant(ctx, tenant, settingsJSON, user.ID, false); err != nil {
		return err
	}
	if err := m.CreateUser(ctx, user); err != nil {
		delete(m.tenants, tenant.ID)
		delete(m.tenantUsers, tenant.ID)
		return err
	}
	return nil
}

func (m *MockRepository) HasUsers(ctx context.Context) (bool, error) {
	return len(m.users) > 0, nil
}

func (m *MockRepository) CreateUser(ctx context.Context, user *User) error {
	if m.createUserErr != nil {
		return m.createUserErr
	}
	m.users[user.ID] = user
	return nil
}

func (m *MockRepository) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	if m.getUserByEmailErr != nil {
		return nil, m.getUserByEmailErr
	}
	for _, u := range m.users {
		if u.Email == email {
			return u, nil
		}
	}
	return nil, ErrUserNotFound
}

func (m *MockRepository) GetUserByID(ctx context.Context, userID string) (*User, error) {
	if m.getUserByIDErr != nil {
		return nil, m.getUserByIDErr
	}
	u, ok := m.users[userID]
	if !ok {
		return nil, ErrUserNotFound
	}
	return u, nil
}

func (m *MockRepository) UpdateUserProfile(ctx context.Context, userID string, fields map[string]any, updatedAt time.Time) error {
	u, ok := m.users[userID]
	if !ok {
		return ErrUserNotFound
	}
	for k, v := range fields {
		switch k {
		case "name":
			u.Name = v.(string)
		case "phone":
			u.Phone = v.(string)
		case "jurisdiction":
			u.Jurisdiction = v.(string)
		case "license_type":
			u.LicenseType = v.(string)
		case "license_number":
			u.LicenseNumber = v.(string)
		}
	}
	u.UpdatedAt = updatedAt
	return nil
}

func (m *MockRepository) UpdateUserPassword(ctx context.Context, userID, passwordHash string, updatedAt time.Time) error {
	if m.updateUserPasswordErr != nil {
		return m.updateUserPasswordErr
	}
	u, ok := m.users[userID]
	if !ok {
		return ErrUserNotFound
	}
	u.PasswordHash = passwordHash
	u.UpdatedAt = updatedAt
	return nil
}

func (m *MockRepository) CreateInvitation(ctx context.Context, inv *UserInvitation) error {
	if m.createInvitationErr != nil {
		return m.createInvitationErr
	}
	m.invitations[inv.Token] = inv
	return nil
}

func (m *MockRepository) GetInvitationByToken(ctx context.Context, token string) (*UserInvitation, error) {
	if m.getInvitationByTokenErr != nil {
		return nil, m.getInvitationByTokenErr
	}
	inv, ok := m.invitations[token]
	if !ok {
		return nil, ErrInvitationNotFound
	}
	return inv, nil
}

func (m *MockRepository) AcceptInvitation(ctx context.Context, inv *UserInvitation, userID string, password string, name string, createUser bool) error {
	if m.acceptInvitationErr != nil {
		return m.acceptInvitationErr
	}
	if createUser {
		m.users[userID] = &User{
			ID:           userID,
			Email:        inv.Email,
			PasswordHash: password,
			Name:         name,
			IsActive:     true,
			CreatedAt:    time.Now(),
			UpdatedAt:    time.Now(),
		}
	}
	m.tenantUsers[inv.TenantID] = append(m.tenantUsers[inv.TenantID], TenantUser{
		TenantID:  inv.TenantID,
		UserID:    userID,
		Role:      inv.Role,
		IsDefault: false,
		CreatedAt: time.Now(),
	})
	now := time.Now()
	inv.AcceptedAt = &now
	return nil
}

func (m *MockRepository) ListInvitations(ctx context.Context, tenantID string) ([]UserInvitation, error) {
	if m.listInvitationsErr != nil {
		return nil, m.listInvitationsErr
	}
	var result []UserInvitation
	for _, inv := range m.invitations {
		if inv.TenantID == tenantID && inv.AcceptedAt == nil && time.Now().Before(inv.ExpiresAt) {
			result = append(result, *inv)
		}
	}
	return result, nil
}

func (m *MockRepository) RevokeInvitation(ctx context.Context, tenantID, invitationID string) error {
	if m.revokeInvitationErr != nil {
		return m.revokeInvitationErr
	}
	for token, inv := range m.invitations {
		if inv.ID == invitationID && inv.TenantID == tenantID && inv.AcceptedAt == nil {
			delete(m.invitations, token)
			return nil
		}
	}
	return errors.New("invitation not found or already accepted")
}

func (m *MockRepository) CheckUserIsMember(ctx context.Context, tenantID, email string) (bool, error) {
	if m.checkUserIsMemberErr != nil {
		return false, m.checkUserIsMemberErr
	}
	return m.userIsMember, nil
}

// Helper to add test data
func (m *MockRepository) AddTestTenant(t *Tenant) {
	m.tenants[t.ID] = t
}

func (m *MockRepository) AddTestUser(u *User) {
	m.users[u.ID] = u
}

func (m *MockRepository) AddTestTenantUser(tu TenantUser) {
	if !tu.IsActive && tu.CreatedAt.IsZero() {
		tu.IsActive = true
	}
	m.tenantUsers[tu.TenantID] = append(m.tenantUsers[tu.TenantID], tu)
}

// =============================================================================
// Service Tests
// =============================================================================

func TestNewServiceWithRepository(t *testing.T) {
	repo := NewMockRepository()
	svc := NewServiceWithRepository(repo)

	assert.NotNil(t, svc)
	assert.NotNil(t, svc.repo)
	assert.Equal(t, defaultPasswordHashCost, svc.passwordHashCost)
}

func TestWithPasswordHashCostClampsBounds(t *testing.T) {
	repo := NewMockRepository()

	svc := NewServiceWithRepository(repo, WithPasswordHashCost(0))
	assert.Equal(t, bcrypt.MinCost, svc.passwordHashCost)

	svc = NewServiceWithRepository(repo, WithPasswordHashCost(bcrypt.MaxCost+1))
	assert.Equal(t, bcrypt.MaxCost, svc.passwordHashCost)

	svc = NewServiceWithRepository(repo, WithPasswordHashCost(bcrypt.MinCost+1))
	assert.Equal(t, bcrypt.MinCost+1, svc.passwordHashCost)
}

func TestService_CreateTenant(t *testing.T) {
	tests := []struct {
		name       string
		req        *CreateTenantRequest
		setupRepo  func(*MockRepository)
		wantErr    bool
		errContain string
	}{
		{
			name: "valid tenant creation",
			req: &CreateTenantRequest{
				Name: "Test Company",
				Slug: "test-company",
			},
			wantErr: false,
		},
		{
			name: "with custom settings",
			req: &CreateTenantRequest{
				Name: "US Company",
				Slug: "us-company",
				Settings: &TenantSettings{

					CountryCode: "US",
				},
			},
			wantErr: false,
		},
		{
			name: "with owner ID",
			req: &CreateTenantRequest{
				Name:    "My Company",
				Slug:    "my-company",
				OwnerID: "user-123",
			},
			wantErr: false,
		},
		{
			name: "slug too short",
			req: &CreateTenantRequest{
				Name: "Test",
				Slug: "ab",
			},
			wantErr:    true,
			errContain: "slug must be between 3 and 50 characters",
		},
		{
			name: "slug with invalid characters",
			req: &CreateTenantRequest{
				Name: "Test",
				Slug: "Test_Company",
			},
			wantErr:    true,
			errContain: "slug must contain only lowercase letters",
		},
		{
			name: "repository error",
			req: &CreateTenantRequest{
				Name: "Test",
				Slug: "test-company",
			},
			setupRepo: func(m *MockRepository) {
				m.createTenantErr = errors.New("db error")
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := NewMockRepository()
			if tt.setupRepo != nil {
				tt.setupRepo(repo)
			}
			svc := newTestServiceWithRepository(repo)

			tenant, err := svc.CreateTenant(context.Background(), tt.req)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContain != "" {
					assert.Contains(t, err.Error(), tt.errContain)
				}
				return
			}

			require.NoError(t, err)
			require.NotNil(t, tenant)
			assert.Equal(t, tt.req.Name, tenant.Name)
			assert.Equal(t, tt.req.Slug, tenant.Slug)
			assert.True(t, tenant.IsActive)
			assert.NotEmpty(t, tenant.ID)
		})
	}
}

func TestService_CreateTenantPropagatesInfrastructureProfile(t *testing.T) {
	repo := NewMockRepository()
	svc := newTestServiceWithRepository(repo)
	vertical := "professional-services"

	created, err := svc.CreateTenant(context.Background(), &CreateTenantRequest{
		Name:     "Profiled Company",
		Slug:     "profiled-company",
		Vertical: &vertical,
	})

	require.NoError(t, err)
	assert.Equal(t, &vertical, created.Vertical)

}

func TestService_GetTenant(t *testing.T) {
	tests := []struct {
		name      string
		tenantID  string
		setupRepo func(*MockRepository)
		wantErr   bool
	}{
		{
			name:     "existing tenant",
			tenantID: "tenant-123",
			setupRepo: func(m *MockRepository) {
				m.AddTestTenant(&Tenant{
					ID:       "tenant-123",
					Name:     "Test Company",
					Slug:     "test-company",
					IsActive: true,
				})
			},
			wantErr: false,
		},
		{
			name:     "not found",
			tenantID: "nonexistent",
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := NewMockRepository()
			if tt.setupRepo != nil {
				tt.setupRepo(repo)
			}
			svc := newTestServiceWithRepository(repo)

			tenant, err := svc.GetTenant(context.Background(), tt.tenantID)

			if tt.wantErr {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, tenant)
			assert.Equal(t, tt.tenantID, tenant.ID)
		})
	}
}

func TestService_GetTenantBySlug(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestTenant(&Tenant{
		ID:       "tenant-123",
		Name:     "Test Company",
		Slug:     "test-company",
		IsActive: true,
	})
	svc := newTestServiceWithRepository(repo)

	t.Run("existing slug", func(t *testing.T) {
		tenant, err := svc.GetTenantBySlug(context.Background(), "test-company")
		require.NoError(t, err)
		assert.Equal(t, "tenant-123", tenant.ID)
	})

	t.Run("not found", func(t *testing.T) {
		_, err := svc.GetTenantBySlug(context.Background(), "nonexistent")
		require.Error(t, err)
	})
}

func TestService_DeleteTenant(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestTenant(&Tenant{
		ID:         "tenant-123",
		Name:       "Test",
		Slug:       "test",
		SchemaName: "tenant_test",
	})
	svc := newTestServiceWithRepository(repo)

	t.Run("delete existing", func(t *testing.T) {
		err := svc.DeleteTenant(context.Background(), "tenant-123")
		require.NoError(t, err)

		// Verify deleted
		_, err = svc.GetTenant(context.Background(), "tenant-123")
		require.Error(t, err)
	})

	t.Run("delete nonexistent", func(t *testing.T) {
		err := svc.DeleteTenant(context.Background(), "nonexistent")
		require.Error(t, err)
	})
}

func TestService_CompleteOnboarding(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestTenant(&Tenant{
		ID:                  "tenant-123",
		OnboardingCompleted: false,
	})
	svc := newTestServiceWithRepository(repo)

	err := svc.CompleteOnboarding(context.Background(), "tenant-123")
	require.NoError(t, err)

	tenant, _ := repo.GetTenant(context.Background(), "tenant-123")
	assert.True(t, tenant.OnboardingCompleted)
}

func TestService_RecordTenantAuditEvent(t *testing.T) {
	repo := NewMockRepository()
	svc := newTestServiceWithRepository(repo)

	event := &TenantAuditEvent{
		TenantID:    "tenant-1",
		ActorUserID: "user-1",
		Action:      AuditActionUserRoleUpdated,
		TargetType:  AuditTargetUser,
		TargetID:    "user-2",
		Metadata: map[string]string{
			"previous_role": RoleViewer,
			"new_role":      RoleAccountant,
		},
	}

	err := svc.RecordTenantAuditEvent(context.Background(), event)
	require.NoError(t, err)
	assert.NotEmpty(t, event.ID)
	assert.False(t, event.CreatedAt.IsZero())

	events, err := svc.ListTenantAuditEvents(context.Background(), "tenant-1", 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, AuditActionUserRoleUpdated, events[0].Action)
	assert.Equal(t, "user-2", events[0].TargetID)
	assert.Equal(t, RoleAccountant, events[0].Metadata["new_role"])
}

func TestService_RecordTenantAuditEventValidatesRequiredFields(t *testing.T) {
	repo := NewMockRepository()
	svc := newTestServiceWithRepository(repo)

	tests := []struct {
		name       string
		event      *TenantAuditEvent
		errContain string
	}{
		{name: "nil event", event: nil, errContain: "audit event is required"},
		{name: "tenant required", event: &TenantAuditEvent{Action: AuditActionUserRemoved, TargetType: AuditTargetUser, TargetID: "user-1"}, errContain: "tenant_id is required"},
		{name: "action required", event: &TenantAuditEvent{TenantID: "tenant-1", TargetType: AuditTargetUser, TargetID: "user-1"}, errContain: "action is required"},
		{name: "target type required", event: &TenantAuditEvent{TenantID: "tenant-1", Action: AuditActionUserRemoved, TargetID: "user-1"}, errContain: "target_type is required"},
		{name: "target id required", event: &TenantAuditEvent{TenantID: "tenant-1", Action: AuditActionUserRemoved, TargetType: AuditTargetUser}, errContain: "target_id is required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := svc.RecordTenantAuditEvent(context.Background(), tt.event)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errContain)
		})
	}
}

func TestService_ListTenantAuditEventsRepositoryError(t *testing.T) {
	repo := NewMockRepository()
	repo.listAuditEventsErr = errors.New("database error")
	svc := newTestServiceWithRepository(repo)

	_, err := svc.ListTenantAuditEvents(context.Background(), "tenant-1", 50)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "database error")
}

func TestService_ListUserTenants(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestTenant(&Tenant{ID: "tenant-1", Name: "Tenant 1", Slug: "t1", IsActive: true})
	repo.AddTestTenant(&Tenant{ID: "tenant-2", Name: "Tenant 2", Slug: "t2", IsActive: true})
	repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleOwner, IsDefault: true})
	repo.AddTestTenantUser(TenantUser{TenantID: "tenant-2", UserID: "user-1", Role: RoleAdmin})

	svc := newTestServiceWithRepository(repo)

	memberships, err := svc.ListUserTenants(context.Background(), "user-1")
	require.NoError(t, err)
	assert.Len(t, memberships, 2)
}

func TestService_AddUserToTenant(t *testing.T) {
	repo := NewMockRepository()
	svc := newTestServiceWithRepository(repo)

	err := svc.AddUserToTenant(context.Background(), "tenant-1", "user-1", RoleAdmin)
	require.NoError(t, err)

	users, _ := repo.ListTenantUsers(context.Background(), "tenant-1")
	assert.Len(t, users, 1)
	assert.Equal(t, RoleAdmin, users[0].Role)
}

func TestService_RemoveUserFromTenant(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleAdmin})
	svc := newTestServiceWithRepository(repo)

	t.Run("remove existing user", func(t *testing.T) {
		err := svc.RemoveUserFromTenant(context.Background(), "tenant-1", "user-1")
		require.NoError(t, err)
	})

	t.Run("user not in tenant", func(t *testing.T) {
		err := svc.RemoveUserFromTenant(context.Background(), "tenant-1", "user-999")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "user not found in tenant")
	})
}

func TestService_GetUserRole(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleAccountant})
	svc := newTestServiceWithRepository(repo)

	t.Run("existing user", func(t *testing.T) {
		role, err := svc.GetUserRole(context.Background(), "tenant-1", "user-1")
		require.NoError(t, err)
		assert.Equal(t, RoleAccountant, role)
	})

	t.Run("user not in tenant", func(t *testing.T) {
		_, err := svc.GetUserRole(context.Background(), "tenant-1", "user-999")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "user not member of tenant")
	})
}

func TestService_GetTenantUser(t *testing.T) {
	t.Run("returns inactive membership", func(t *testing.T) {
		repo := NewMockRepository()
		createdAt := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
		repo.AddTestTenantUser(TenantUser{
			TenantID:  "tenant-1",
			UserID:    "user-1",
			Role:      RoleViewer,
			IsActive:  false,
			CreatedAt: createdAt,
		})
		svc := newTestServiceWithRepository(repo)

		membership, err := svc.GetTenantUser(context.Background(), "tenant-1", "user-1")

		require.NoError(t, err)
		require.NotNil(t, membership)
		assert.Equal(t, RoleViewer, membership.Role)
		assert.False(t, membership.IsActive)
		assert.Equal(t, createdAt, membership.CreatedAt)
	})

	t.Run("maps missing membership", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)

		_, err := svc.GetTenantUser(context.Background(), "tenant-1", "missing")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "user not member of tenant")
	})

	t.Run("propagates repository error", func(t *testing.T) {
		repo := NewMockRepository()
		repo.getTenantUserErr = errors.New("database error")
		svc := newTestServiceWithRepository(repo)

		_, err := svc.GetTenantUser(context.Background(), "tenant-1", "user-1")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "database error")
	})
}

func TestService_CreateUser(t *testing.T) {
	t.Run("valid user", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)
		user, err := svc.CreateUser(context.Background(), &CreateUserRequest{
			Email:    "  Test@Example.COM  ",
			Password: "password123",
			Name:     "Test User",
		})
		require.NoError(t, err)
		assert.Equal(t, "test@example.com", user.Email) // normalized
		assert.NotEmpty(t, user.PasswordHash)
	})

	t.Run("duplicate email", func(t *testing.T) {
		repo := NewMockRepository()
		repo.createUserErr = ErrEmailExists
		svc := newTestServiceWithRepository(repo)
		_, err := svc.CreateUser(context.Background(), &CreateUserRequest{
			Email:    "test@example.com",
			Password: "password",
			Name:     "Test",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "email already exists")
	})

	t.Run("repository error", func(t *testing.T) {
		repo := NewMockRepository()
		repo.createUserErr = errors.New("database connection failed")
		svc := newTestServiceWithRepository(repo)
		_, err := svc.CreateUser(context.Background(), &CreateUserRequest{
			Email:    "test@example.com",
			Password: "password",
			Name:     "Test",
		})
		require.Error(t, err)
	})
}

func TestService_GetUserByEmail(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestUser(&User{
		ID:    "user-123",
		Email: "test@example.com",
		Name:  "Test User",
	})
	svc := newTestServiceWithRepository(repo)

	t.Run("existing user", func(t *testing.T) {
		user, err := svc.GetUserByEmail(context.Background(), "test@example.com")
		require.NoError(t, err)
		assert.Equal(t, "user-123", user.ID)
	})

	t.Run("not found", func(t *testing.T) {
		_, err := svc.GetUserByEmail(context.Background(), "nonexistent@example.com")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "user not found")
	})
}

func TestService_GetUserByID(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestUser(&User{ID: "user-123", Email: "test@example.com"})
	svc := newTestServiceWithRepository(repo)

	t.Run("existing user", func(t *testing.T) {
		user, err := svc.GetUserByID(context.Background(), "user-123")
		require.NoError(t, err)
		assert.Equal(t, "test@example.com", user.Email)
	})

	t.Run("not found", func(t *testing.T) {
		_, err := svc.GetUserByID(context.Background(), "nonexistent")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "user not found")
	})
}

func TestService_ChangeUserPassword(t *testing.T) {
	t.Run("changes password after verifying current password", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)
		user, err := svc.CreateUser(context.Background(), &CreateUserRequest{
			Email:    "change@example.com",
			Password: "oldpassword123",
			Name:     "Change User",
		})
		require.NoError(t, err)

		err = svc.ChangeUserPassword(context.Background(), user.ID, "oldpassword123", "newpassword123")
		require.NoError(t, err)

		updated, err := svc.GetUserByID(context.Background(), user.ID)
		require.NoError(t, err)
		assert.True(t, svc.ValidatePassword(updated, "newpassword123"))
		assert.False(t, svc.ValidatePassword(updated, "oldpassword123"))
	})

	t.Run("rejects invalid current password", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)
		user, err := svc.CreateUser(context.Background(), &CreateUserRequest{
			Email:    "wrong-current@example.com",
			Password: "oldpassword123",
			Name:     "Wrong Current",
		})
		require.NoError(t, err)

		err = svc.ChangeUserPassword(context.Background(), user.ID, "wrongpassword", "newpassword123")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "current password is incorrect")
	})

	t.Run("rejects weak or reused new password", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)
		user, err := svc.CreateUser(context.Background(), &CreateUserRequest{
			Email:    "weak@example.com",
			Password: "oldpassword123",
			Name:     "Weak User",
		})
		require.NoError(t, err)

		err = svc.ChangeUserPassword(context.Background(), user.ID, "oldpassword123", "short")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "at least 8 characters")

		err = svc.ChangeUserPassword(context.Background(), user.ID, "oldpassword123", "oldpassword123")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "different")
	})
}

func TestService_ChangeUserPasswordValidationAndRepositoryErrors(t *testing.T) {
	t.Run("validates required fields before repository lookup", func(t *testing.T) {
		svc := newTestServiceWithRepository(NewMockRepository())

		err := svc.ChangeUserPassword(context.Background(), " ", "oldpassword123", "newpassword123")
		require.ErrorContains(t, err, "user ID is required")

		err = svc.ChangeUserPassword(context.Background(), "user-1", "", "newpassword123")
		require.ErrorContains(t, err, "current password and new password are required")

		err = svc.ChangeUserPassword(context.Background(), "user-1", "oldpassword123", "")
		require.ErrorContains(t, err, "current password and new password are required")
	})

	t.Run("maps missing and inactive users", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)

		err := svc.ChangeUserPassword(context.Background(), "missing-user", "oldpassword123", "newpassword123")
		require.ErrorContains(t, err, "user not found")

		passwordHash, err := svc.hashPassword("oldpassword123")
		require.NoError(t, err)
		repo.AddTestUser(&User{
			ID:           "disabled-user",
			Email:        "disabled@example.com",
			Name:         "Disabled User",
			PasswordHash: string(passwordHash),
			IsActive:     false,
		})

		err = svc.ChangeUserPassword(context.Background(), "disabled-user", "oldpassword123", "newpassword123")
		require.ErrorContains(t, err, "account is disabled")
	})

	t.Run("propagates get user repository error", func(t *testing.T) {
		repo := NewMockRepository()
		repo.getUserByIDErr = assert.AnError
		svc := newTestServiceWithRepository(repo)

		err := svc.ChangeUserPassword(context.Background(), "user-1", "oldpassword123", "newpassword123")
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("maps update missing user", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)
		user, err := svc.CreateUser(context.Background(), &CreateUserRequest{
			Email:    "update-missing@example.com",
			Password: "oldpassword123",
			Name:     "Update Missing",
		})
		require.NoError(t, err)
		repo.updateUserPasswordErr = ErrUserNotFound

		err = svc.ChangeUserPassword(context.Background(), user.ID, "oldpassword123", "newpassword123")
		require.ErrorContains(t, err, "user not found")
	})

	t.Run("propagates update repository error", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)
		user, err := svc.CreateUser(context.Background(), &CreateUserRequest{
			Email:    "update-error@example.com",
			Password: "oldpassword123",
			Name:     "Update Error",
		})
		require.NoError(t, err)
		repo.updateUserPasswordErr = assert.AnError

		err = svc.ChangeUserPassword(context.Background(), user.ID, "oldpassword123", "newpassword123")
		require.ErrorIs(t, err, assert.AnError)
	})
}

func TestService_CreateInvitation(t *testing.T) {
	tests := []struct {
		name       string
		tenantID   string
		invitedBy  string
		req        *CreateInvitationRequest
		setupRepo  func(*MockRepository)
		wantErr    bool
		errContain string
	}{
		{
			name:      "valid invitation",
			tenantID:  "tenant-1",
			invitedBy: "user-1",
			req: &CreateInvitationRequest{
				Email: "newuser@example.com",
				Role:  RoleAdmin,
			},
			wantErr: false,
		},
		{
			name:      "invalid role",
			tenantID:  "tenant-1",
			invitedBy: "user-1",
			req: &CreateInvitationRequest{
				Email: "test@example.com",
				Role:  "invalid",
			},
			wantErr:    true,
			errContain: "invalid role",
		},
		{
			name:      "empty email",
			tenantID:  "tenant-1",
			invitedBy: "user-1",
			req: &CreateInvitationRequest{
				Email: "   ",
				Role:  RoleAdmin,
			},
			wantErr:    true,
			errContain: "email is required",
		},
		{
			name:      "user already member",
			tenantID:  "tenant-1",
			invitedBy: "user-1",
			req: &CreateInvitationRequest{
				Email: "existing@example.com",
				Role:  RoleAdmin,
			},
			setupRepo: func(m *MockRepository) {
				m.userIsMember = true
			},
			wantErr:    true,
			errContain: "already a member",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := NewMockRepository()
			if tt.setupRepo != nil {
				tt.setupRepo(repo)
			}
			svc := newTestServiceWithRepository(repo)

			inv, err := svc.CreateInvitation(context.Background(), tt.tenantID, tt.invitedBy, tt.req)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContain != "" {
					assert.Contains(t, err.Error(), tt.errContain)
				}
				return
			}

			require.NoError(t, err)
			require.NotNil(t, inv)
			assert.NotEmpty(t, inv.Token)
			assert.Equal(t, tt.tenantID, inv.TenantID)
		})
	}
}

func TestService_GetInvitationByToken(t *testing.T) {
	repo := NewMockRepository()
	validInv := &UserInvitation{
		ID:        "inv-1",
		TenantID:  "tenant-1",
		Email:     "test@example.com",
		Role:      RoleAdmin,
		Token:     "valid-token",
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
	repo.invitations["valid-token"] = validInv
	svc := newTestServiceWithRepository(repo)

	t.Run("valid token", func(t *testing.T) {
		inv, err := svc.GetInvitationByToken(context.Background(), "valid-token")
		require.NoError(t, err)
		assert.Equal(t, "inv-1", inv.ID)
	})

	t.Run("not found", func(t *testing.T) {
		_, err := svc.GetInvitationByToken(context.Background(), "invalid")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invitation not found")
	})

	t.Run("expired", func(t *testing.T) {
		expiredInv := &UserInvitation{
			ID:        "inv-2",
			Token:     "expired-token",
			ExpiresAt: time.Now().Add(-24 * time.Hour),
		}
		repo.invitations["expired-token"] = expiredInv

		_, err := svc.GetInvitationByToken(context.Background(), "expired-token")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "expired")
	})

	t.Run("already accepted", func(t *testing.T) {
		now := time.Now()
		acceptedInv := &UserInvitation{
			ID:         "inv-3",
			Token:      "accepted-token",
			ExpiresAt:  time.Now().Add(24 * time.Hour),
			AcceptedAt: &now,
		}
		repo.invitations["accepted-token"] = acceptedInv

		_, err := svc.GetInvitationByToken(context.Background(), "accepted-token")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "already accepted")
	})
}

func TestService_AcceptInvitation(t *testing.T) {
	tests := []struct {
		name       string
		req        *AcceptInvitationRequest
		setupRepo  func(*MockRepository)
		wantErr    bool
		errContain string
	}{
		{
			name: "new user with short password is rejected",
			req:  &AcceptInvitationRequest{Token: "valid-token", Password: "short", Name: "New User"},
			setupRepo: func(m *MockRepository) {
				m.invitations["valid-token"] = &UserInvitation{
					ID: "inv-1", TenantID: "tenant-1", Email: "new@example.com", Role: RoleAdmin,
					Token: "valid-token", ExpiresAt: time.Now().Add(24 * time.Hour),
				}
			},
			wantErr:    true,
			errContain: "at least 8 characters",
		},
		{
			name: "new user accepts",
			req: &AcceptInvitationRequest{
				Token:    "valid-token",
				Password: "password123",
				Name:     "New User",
			},
			setupRepo: func(m *MockRepository) {
				m.invitations["valid-token"] = &UserInvitation{
					ID:        "inv-1",
					TenantID:  "tenant-1",
					Email:     "new@example.com",
					Role:      RoleAdmin,
					Token:     "valid-token",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				}
				m.AddTestTenant(&Tenant{ID: "tenant-1", Name: "Test", Slug: "test"})
			},
			wantErr: false,
		},
		{
			name: "existing user accepts",
			req: &AcceptInvitationRequest{
				Token: "valid-token",
			},
			setupRepo: func(m *MockRepository) {
				m.invitations["valid-token"] = &UserInvitation{
					ID:        "inv-1",
					TenantID:  "tenant-1",
					Email:     "existing@example.com",
					Role:      RoleAdmin,
					Token:     "valid-token",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				}
				m.AddTestTenant(&Tenant{ID: "tenant-1", Name: "Test", Slug: "test"})
				m.AddTestUser(&User{ID: "user-1", Email: "existing@example.com"})
			},
			wantErr: false,
		},
		{
			name: "new user without password",
			req: &AcceptInvitationRequest{
				Token: "valid-token",
				Name:  "New User",
			},
			setupRepo: func(m *MockRepository) {
				m.invitations["valid-token"] = &UserInvitation{
					ID:        "inv-1",
					TenantID:  "tenant-1",
					Email:     "new@example.com",
					Role:      RoleAdmin,
					Token:     "valid-token",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				}
			},
			wantErr:    true,
			errContain: "password and name are required",
		},
		{
			name: "new user without name",
			req: &AcceptInvitationRequest{
				Token:    "valid-token",
				Password: "password123",
			},
			setupRepo: func(m *MockRepository) {
				m.invitations["valid-token"] = &UserInvitation{
					ID:        "inv-1",
					TenantID:  "tenant-1",
					Email:     "new@example.com",
					Role:      RoleAdmin,
					Token:     "valid-token",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				}
			},
			wantErr:    true,
			errContain: "password and name are required",
		},
		{
			name: "invalid token",
			req: &AcceptInvitationRequest{
				Token:    "invalid-token",
				Password: "password123",
				Name:     "New User",
			},
			wantErr:    true,
			errContain: "invitation not found",
		},
		{
			name: "repository accept error",
			req: &AcceptInvitationRequest{
				Token:    "valid-token",
				Password: "password123",
				Name:     "New User",
			},
			setupRepo: func(m *MockRepository) {
				m.invitations["valid-token"] = &UserInvitation{
					ID:        "inv-1",
					TenantID:  "tenant-1",
					Email:     "new@example.com",
					Role:      RoleAdmin,
					Token:     "valid-token",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				}
				m.acceptInvitationErr = errors.New("database error")
			},
			wantErr: true,
		},
		{
			name: "get user by email error",
			req: &AcceptInvitationRequest{
				Token:    "valid-token",
				Password: "password123",
				Name:     "New User",
			},
			setupRepo: func(m *MockRepository) {
				m.invitations["valid-token"] = &UserInvitation{
					ID:        "inv-1",
					TenantID:  "tenant-1",
					Email:     "new@example.com",
					Role:      RoleAdmin,
					Token:     "valid-token",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				}
				m.getUserByEmailErr = errors.New("database error")
			},
			wantErr:    true,
			errContain: "check user",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := NewMockRepository()
			if tt.setupRepo != nil {
				tt.setupRepo(repo)
			}
			svc := newTestServiceWithRepository(repo)

			membership, err := svc.AcceptInvitation(context.Background(), tt.req)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContain != "" {
					assert.Contains(t, err.Error(), tt.errContain)
				}
				return
			}

			require.NoError(t, err)
			require.NotNil(t, membership)
		})
	}
}

func TestService_AcceptInvitation_GetTenantError(t *testing.T) {
	repo := NewMockRepository()
	// Setup valid invitation
	repo.invitations["valid-token"] = &UserInvitation{
		ID:        "inv-1",
		TenantID:  "tenant-1",
		Email:     "existing@example.com",
		Role:      RoleAdmin,
		Token:     "valid-token",
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
	// Add existing user
	repo.AddTestUser(&User{ID: "user-1", Email: "existing@example.com"})
	// Don't add tenant - GetTenant will fail
	repo.getTenantErr = errors.New("tenant not found")

	svc := newTestServiceWithRepository(repo)

	_, err := svc.AcceptInvitation(context.Background(), &AcceptInvitationRequest{
		Token: "valid-token",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "get tenant")
}

func TestService_CreateInvitation_CheckMemberError(t *testing.T) {
	repo := NewMockRepository()
	repo.checkUserIsMemberErr = errors.New("database error")
	svc := newTestServiceWithRepository(repo)

	_, err := svc.CreateInvitation(context.Background(), "tenant-1", "user-1", &CreateInvitationRequest{
		Email: "test@example.com",
		Role:  RoleAdmin,
	})
	require.Error(t, err)
}

func TestService_CreateInvitation_RepositoryError(t *testing.T) {
	repo := NewMockRepository()
	repo.createInvitationErr = errors.New("database error")
	svc := newTestServiceWithRepository(repo)

	_, err := svc.CreateInvitation(context.Background(), "tenant-1", "user-1", &CreateInvitationRequest{
		Email: "test@example.com",
		Role:  RoleAdmin,
	})
	require.Error(t, err)
}

func TestService_GetInvitationByToken_RepositoryError(t *testing.T) {
	repo := NewMockRepository()
	repo.getInvitationByTokenErr = errors.New("database error")
	svc := newTestServiceWithRepository(repo)

	_, err := svc.GetInvitationByToken(context.Background(), "token")
	require.Error(t, err)
}

func TestService_RemoveTenantUser_RepositoryError(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleAdmin})
	repo.getUserRoleErr = errors.New("database error")
	svc := newTestServiceWithRepository(repo)

	err := svc.RemoveTenantUser(context.Background(), "tenant-1", "user-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "check user role")
}

func TestService_UpdateTenantUserRole_RepositoryError(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleAdmin})
	repo.getUserRoleErr = errors.New("database error")
	svc := newTestServiceWithRepository(repo)

	err := svc.UpdateTenantUserRole(context.Background(), "tenant-1", "user-1", RoleViewer)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "check current role")
}

func TestService_ListInvitations(t *testing.T) {
	repo := NewMockRepository()
	repo.invitations["token-1"] = &UserInvitation{
		ID:        "inv-1",
		TenantID:  "tenant-1",
		Email:     "test1@example.com",
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
	repo.invitations["token-2"] = &UserInvitation{
		ID:        "inv-2",
		TenantID:  "tenant-1",
		Email:     "test2@example.com",
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
	svc := newTestServiceWithRepository(repo)

	invitations, err := svc.ListInvitations(context.Background(), "tenant-1")
	require.NoError(t, err)
	assert.Len(t, invitations, 2)
}

func TestService_RevokeInvitation(t *testing.T) {
	repo := NewMockRepository()
	repo.invitations["token-1"] = &UserInvitation{
		ID:        "inv-1",
		TenantID:  "tenant-1",
		Token:     "token-1",
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
	svc := newTestServiceWithRepository(repo)

	err := svc.RevokeInvitation(context.Background(), "tenant-1", "inv-1")
	require.NoError(t, err)

	// Verify deleted
	invitations, _ := svc.ListInvitations(context.Background(), "tenant-1")
	assert.Len(t, invitations, 0)
}

func TestService_RemoveTenantUser(t *testing.T) {
	tests := []struct {
		name       string
		tenantID   string
		userID     string
		setupRepo  func(*MockRepository)
		wantErr    bool
		errContain string
	}{
		{
			name:     "remove admin user",
			tenantID: "tenant-1",
			userID:   "user-1",
			setupRepo: func(m *MockRepository) {
				m.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleAdmin})
			},
			wantErr: false,
		},
		{
			name:     "cannot remove owner",
			tenantID: "tenant-1",
			userID:   "user-owner",
			setupRepo: func(m *MockRepository) {
				m.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-owner", Role: RoleOwner})
			},
			wantErr:    true,
			errContain: "cannot remove owner",
		},
		{
			name:     "user not in tenant",
			tenantID: "tenant-1",
			userID:   "nonexistent",
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := NewMockRepository()
			if tt.setupRepo != nil {
				tt.setupRepo(repo)
			}
			svc := newTestServiceWithRepository(repo)

			err := svc.RemoveTenantUser(context.Background(), tt.tenantID, tt.userID)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContain != "" {
					assert.Contains(t, err.Error(), tt.errContain)
				}
				return
			}

			require.NoError(t, err)
		})
	}
}

func TestService_UpdateTenantUserRole(t *testing.T) {
	tests := []struct {
		name       string
		tenantID   string
		userID     string
		newRole    string
		setupRepo  func(*MockRepository)
		wantErr    bool
		errContain string
	}{
		{
			name:     "update to admin",
			tenantID: "tenant-1",
			userID:   "user-1",
			newRole:  RoleAdmin,
			setupRepo: func(m *MockRepository) {
				m.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleViewer})
			},
			wantErr: false,
		},
		{
			name:       "invalid role",
			tenantID:   "tenant-1",
			userID:     "user-1",
			newRole:    "invalid",
			wantErr:    true,
			errContain: "invalid role",
		},
		{
			name:     "cannot assign owner role",
			tenantID: "tenant-1",
			userID:   "user-1",
			newRole:  RoleOwner,
			setupRepo: func(m *MockRepository) {
				m.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleViewer})
			},
			wantErr:    true,
			errContain: "invalid role",
		},
		{
			name:     "cannot change owner role",
			tenantID: "tenant-1",
			userID:   "user-owner",
			newRole:  RoleAdmin,
			setupRepo: func(m *MockRepository) {
				m.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-owner", Role: RoleOwner})
			},
			wantErr:    true,
			errContain: "cannot change owner role",
		},
		{
			name:     "user not in tenant",
			tenantID: "tenant-1",
			userID:   "nonexistent",
			newRole:  RoleAdmin,
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := NewMockRepository()
			if tt.setupRepo != nil {
				tt.setupRepo(repo)
			}
			svc := newTestServiceWithRepository(repo)

			err := svc.UpdateTenantUserRole(context.Background(), tt.tenantID, tt.userID, tt.newRole)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContain != "" {
					assert.Contains(t, err.Error(), tt.errContain)
				}
				return
			}

			require.NoError(t, err)
		})
	}
}

func TestService_SetTenantUserActive(t *testing.T) {
	t.Run("suspends non-owner membership", func(t *testing.T) {
		repo := NewMockRepository()
		repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleViewer, IsActive: true})
		svc := newTestServiceWithRepository(repo)

		err := svc.SetTenantUserActive(context.Background(), "tenant-1", "user-1", false)

		require.NoError(t, err)
		membership, err := repo.GetTenantUser(context.Background(), "tenant-1", "user-1")
		require.NoError(t, err)
		assert.False(t, membership.IsActive)
	})

	t.Run("cannot change owner membership status", func(t *testing.T) {
		repo := NewMockRepository()
		repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "owner-1", Role: RoleOwner, IsActive: true})
		svc := newTestServiceWithRepository(repo)

		err := svc.SetTenantUserActive(context.Background(), "tenant-1", "owner-1", false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot change owner membership status")
	})

	t.Run("no-op when membership already has requested status", func(t *testing.T) {
		repo := NewMockRepository()
		repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleViewer, IsActive: true})
		svc := newTestServiceWithRepository(repo)

		err := svc.SetTenantUserActive(context.Background(), "tenant-1", "user-1", true)

		require.NoError(t, err)
		membership, err := repo.GetTenantUser(context.Background(), "tenant-1", "user-1")
		require.NoError(t, err)
		assert.True(t, membership.IsActive)
	})

	t.Run("maps missing membership", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)

		err := svc.SetTenantUserActive(context.Background(), "tenant-1", "missing", false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "user not found in tenant")
	})

	t.Run("wraps membership lookup error", func(t *testing.T) {
		repo := NewMockRepository()
		repo.getTenantUserErr = errors.New("database error")
		svc := newTestServiceWithRepository(repo)

		err := svc.SetTenantUserActive(context.Background(), "tenant-1", "user-1", false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "check current membership")
	})
}

func TestService_ListTenantUsers(t *testing.T) {
	repo := NewMockRepository()
	repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-1", Role: RoleOwner})
	repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-2", Role: RoleAdmin})
	repo.AddTestTenantUser(TenantUser{TenantID: "tenant-1", UserID: "user-3", Role: RoleViewer})

	svc := newTestServiceWithRepository(repo)

	users, err := svc.ListTenantUsers(context.Background(), "tenant-1")
	require.NoError(t, err)
	assert.Len(t, users, 3)
}

func TestService_CreateUser_PasswordTooLong(t *testing.T) {
	repo := NewMockRepository()
	svc := newTestServiceWithRepository(repo)

	// bcrypt has a 72 byte limit for passwords
	longPassword := string(make([]byte, 100))

	_, err := svc.CreateUser(context.Background(), &CreateUserRequest{
		Email:    "test@example.com",
		Password: longPassword,
		Name:     "Test User",
	})

	// bcrypt returns error for passwords > 72 bytes
	require.Error(t, err)
	assert.Contains(t, err.Error(), "hash password")
}

func TestService_CreateUser_BcryptCost(t *testing.T) {
	repo := NewMockRepository()
	svc := NewServiceWithRepository(repo)

	_, err := svc.CreateUser(context.Background(), &CreateUserRequest{
		Email:    "bcrypttest@example.com",
		Password: "testpassword123",
		Name:     "Test User",
	})
	require.NoError(t, err)

	// Get the created user and check hash format
	user, exists := repo.users[""]
	// Find the user by iterating since ID is generated
	for _, u := range repo.users {
		if u.Email == "bcrypttest@example.com" {
			user = u
			exists = true
			break
		}
	}
	require.True(t, exists, "User should be created")

	// bcrypt hash format: $2a$<cost>$<salt+hash>
	// Cost 12 should produce $2a$12$...
	if !strings.HasPrefix(user.PasswordHash, "$2a$12$") {
		t.Errorf("Expected bcrypt cost 12 ($2a$12$...), got hash prefix: %s", user.PasswordHash[:7])
	}
}

func TestService_CreateTenantIgnoresAISwitch(t *testing.T) {
	repo := NewMockRepository()
	svc := newTestServiceWithRepository(repo)
	off := false
	settings := DefaultSettings()
	settings.AIEnabled = &off

	created, err := svc.CreateTenant(context.Background(), &CreateTenantRequest{Name: "Firm", Slug: "firm-ai", Settings: &settings})

	require.NoError(t, err)
	assert.Nil(t, repo.tenants[created.ID].Settings.AIEnabled, "the switch changes only through the audited update")
}

func TestCreateFirstOwner(t *testing.T) {
	ctx := context.Background()
	req := func(firm string) *CreateFirstOwnerRequest {
		return &CreateFirstOwnerRequest{
			CreateUserRequest: CreateUserRequest{Email: "Owner@Example.com", Password: "securepassword123", Name: "Owner"},
			FirmName:          firm,
		}
	}

	t.Run("creates owner and tenant together", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)
		user, firm, err := svc.CreateFirstOwner(ctx, req("  Acme Law, LLP  "))
		require.NoError(t, err)
		assert.Equal(t, "owner@example.com", user.Email)
		assert.Equal(t, "acme-law-llp", firm.Slug)
		assert.Equal(t, "tenant_acme_law_llp", firm.SchemaName)
		assert.False(t, firm.OnboardingCompleted)
		require.Len(t, repo.tenantUsers[firm.ID], 1)
		assert.Equal(t, RoleOwner, repo.tenantUsers[firm.ID][0].Role)
	})

	t.Run("blank firm name is rejected before writes", func(t *testing.T) {
		repo := NewMockRepository()
		_, _, err := newTestServiceWithRepository(repo).CreateFirstOwner(ctx, req("   "))
		require.Error(t, err)
		assert.Empty(t, repo.users)
		assert.Empty(t, repo.tenants)
	})

	t.Run("non-ASCII firm name falls back to a stable valid slug", func(t *testing.T) {
		repo := NewMockRepository()
		_, firm, err := newTestServiceWithRepository(repo).CreateFirstOwner(ctx, req("法律事务所"))
		require.NoError(t, err)
		assert.Regexp(t, slugRegex, firm.Slug)
		assert.True(t, strings.HasPrefix(firm.Slug, "firm-"))
	})

	t.Run("closed once a user exists", func(t *testing.T) {
		repo := NewMockRepository()
		svc := newTestServiceWithRepository(repo)
		_, _, err := svc.CreateFirstOwner(ctx, req("Acme Law"))
		require.NoError(t, err)
		_, _, err = svc.CreateFirstOwner(ctx, req("Other Firm"))
		assert.ErrorIs(t, err, ErrRegistrationClosed)
		assert.Len(t, repo.tenants, 1)
	})

	t.Run("firm name over 120 runes is rejected before writes", func(t *testing.T) {
		repo := NewMockRepository()
		_, _, err := newTestServiceWithRepository(repo).CreateFirstOwner(ctx, req(strings.Repeat("é", 121)))
		require.ErrorIs(t, err, ErrInvalidFirstOwner)
		assert.Empty(t, repo.users)
		assert.Empty(t, repo.tenants)
	})

	t.Run("firm name of exactly 120 runes is accepted", func(t *testing.T) {
		repo := NewMockRepository()
		_, firm, err := newTestServiceWithRepository(repo).CreateFirstOwner(ctx, req(strings.Repeat("a", 120)))
		require.NoError(t, err)
		assert.Len(t, firm.Slug, 50, "long names truncate to the 50-char slug limit")
	})

	t.Run("slug truncates to 50 chars", func(t *testing.T) {
		repo := NewMockRepository()
		_, firm, err := newTestServiceWithRepository(repo).CreateFirstOwner(ctx, req(strings.Repeat("ab cd ", 20)))
		require.NoError(t, err)
		assert.LessOrEqual(t, len(firm.Slug), 50)
		assert.NotEmpty(t, firm.Slug)
		assert.False(t, strings.HasSuffix(firm.Slug, "-"))
	})

	t.Run("two-char normalized name falls back to firm-prefixed slug", func(t *testing.T) {
		repo := NewMockRepository()
		_, firm, err := newTestServiceWithRepository(repo).CreateFirstOwner(ctx, req("AB"))
		require.NoError(t, err)
		assert.Regexp(t, `^firm-[0-9a-f]{8}$`, firm.Slug)
	})

	t.Run("orphan firm with zero users blocks creation and writes nothing", func(t *testing.T) {
		repo := NewMockRepository()
		repo.tenants["orphan"] = &Tenant{ID: "orphan", Slug: "orphan-firm"}
		_, _, err := newTestServiceWithRepository(repo).CreateFirstOwner(ctx, req("Acme Law"))
		assert.ErrorIs(t, err, ErrFirmExists)
		assert.Empty(t, repo.users)
		assert.Len(t, repo.tenants, 1)
	})

	t.Run("forced failure rolls back user and tenant", func(t *testing.T) {
		repo := NewMockRepository()
		repo.createFirstOwnerErr = errors.New("schema failed")
		_, _, err := newTestServiceWithRepository(repo).CreateFirstOwner(ctx, req("Acme Law"))
		require.Error(t, err)
		assert.Empty(t, repo.users)
		assert.Empty(t, repo.tenants)
	})
}
