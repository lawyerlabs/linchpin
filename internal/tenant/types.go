package tenant

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Tenant represents a company/organization using the system
type Tenant struct {
	ChatRetentionDays   int            `json:"chat_retention_days"`
	ID                  string         `json:"id"`
	Name                string         `json:"name"`
	Slug                string         `json:"slug"`
	SchemaName          string         `json:"schema_name"`
	Settings            TenantSettings `json:"settings"`
	IsActive            bool           `json:"is_active"`
	OnboardingCompleted bool           `json:"onboarding_completed"`
	Vertical            *string        `json:"vertical,omitempty"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
}

// TenantSettings contains configurable settings for a tenant
type TenantSettings struct {
	// FinanceAssistantProvider is an explicit opt-in to share finance context with the model.
	FinanceAssistantProvider bool            `json:"finance_assistant_provider,omitempty"`
	ChatAgents               map[string]bool `json:"chat_agents,omitempty"`
	// AIEnabled is the workspace AI off switch (ADR-012). Unset means on. Only SetAIEnabled writes it.
	AIEnabled   *bool  `json:"ai_enabled,omitempty"`
	CountryCode string `json:"country_code"`
	Timezone    string `json:"timezone"`
	DateFormat  string `json:"date_format"`
	RegCode     string `json:"reg_code,omitempty"`
	Address     string `json:"address,omitempty"`
	Email       string `json:"email,omitempty"`
	Phone       string `json:"phone,omitempty"`
	Logo        string `json:"logo,omitempty"`

	// Practice profile, set during onboarding; see practice.go for allowed values.
	FirmType            string         `json:"firm_type,omitempty"`
	Province            string         `json:"province,omitempty"`
	FirmSize            string         `json:"firm_size,omitempty"`
	PracticeAreas       []PracticeArea `json:"practice_areas,omitempty"`
	PrimaryPracticeArea string         `json:"primary_practice_area,omitempty"`
	ClientsServed       []string       `json:"clients_served,omitempty"`
	PracticeDescription string         `json:"practice_description,omitempty"`
	MatterLabel         string         `json:"matter_label,omitempty"`
	MatterLabelPlural   string         `json:"matter_label_plural,omitempty"`

	// ClearPractice lists clearable practice text fields an update sent as "". Set by UpdateTenantRequest.UnmarshalJSON.
	ClearPractice []string `json:"-"`
}

const (
	AuditActionUserRoleUpdated     = "user_role_updated"
	AuditActionUserRemoved         = "user_removed"
	AuditActionInvitationCreated   = "invitation_created"
	AuditActionInvitationRevoked   = "invitation_revoked"
	AuditActionTenantUpdated       = "tenant_updated"
	AuditActionUserSessionRevoked  = "user_session_revoked"
	AuditActionUserSessionsRevoked = "user_sessions_revoked"
	AuditActionUserAPITokenRevoked = "user_api_token_revoked" // #nosec G101 -- audit action label, not a credential.
	AuditActionUserStatusUpdated   = "user_status_updated"

	AuditActionProviderKeysUpdated              = "provider_keys_updated"
	AuditActionProviderKeysRemoved              = "provider_keys_removed"
	AuditActionProviderAcknowledged             = "provider_acknowledged"
	AuditActionProviderAcknowledgementWithdrawn = "provider_acknowledgement_withdrawn"
	AuditActionAgentModelAssigned               = "agent_model_assigned"
	AuditActionAgentModelRemoved                = "agent_model_removed"

	AuditTargetUser       = "user"
	AuditTargetInvitation = "invitation"
	AuditTargetTenant     = "tenant"
	AuditTargetProvider   = "provider"
	AuditTargetAgent      = "agent"
)

// TenantAuditEvent records tenant administration and security-sensitive actions.
type TenantAuditEvent struct {
	ID          string            `json:"id"`
	TenantID    string            `json:"tenant_id"`
	ActorUserID string            `json:"actor_user_id,omitempty"`
	Action      string            `json:"action"`
	TargetType  string            `json:"target_type"`
	TargetID    string            `json:"target_id"`
	TargetEmail string            `json:"target_email,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
}

// DefaultSettings returns default tenant settings for an Ontario firm
func DefaultSettings() TenantSettings {
	return TenantSettings{
		CountryCode: "CA",
		Timezone:    "America/Toronto",
		DateFormat:  "YYYY-MM-DD",
	}
}

// Scan implements the sql.Scanner interface for TenantSettings
func (s *TenantSettings) Scan(src interface{}) error {
	switch v := src.(type) {
	case []byte:
		return json.Unmarshal(v, s)
	case string:
		return json.Unmarshal([]byte(v), s)
	}
	*s = DefaultSettings()
	return nil
}

// User represents a system user
type User struct {
	ID            string `json:"id"`
	Email         string `json:"email"`
	PasswordHash  string `json:"-"`
	Name          string `json:"name"`
	IsActive      bool   `json:"is_active"`
	Phone         string `json:"phone"`
	Jurisdiction  string `json:"jurisdiction"`
	LicenseType   string `json:"license_type"`
	LicenseNumber string `json:"license_number"`
	// IsInstanceOperator may administer the whole installation, whatever the user's firm roles.
	IsInstanceOperator bool      `json:"is_instance_operator"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// TenantUser represents a user's membership in a tenant
type TenantUser struct {
	Name      string    `json:"name,omitempty"`
	Email     string    `json:"email,omitempty"`
	TenantID  string    `json:"tenant_id"`
	UserID    string    `json:"user_id"`
	Role      string    `json:"role"`
	IsDefault bool      `json:"is_default"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

// Role constants
const (
	RoleOwner      = "owner"      // Full access - can manage everything including organization
	RoleAdmin      = "admin"      // Administrative access - can manage users and settings
	RoleAccountant = "accountant" // Accounting access - can manage all accounting functions
	RoleViewer     = "viewer"     // Read-only access - can only view reports
)

// RolePermissions defines what each role can do
type RolePermissions struct {
	CanManageUsers    bool
	CanManageSettings bool
	CanCreateEntries  bool
	// CanApproveEntries finalizes the ledger: posting and voiding manual journal entries,
	// approving and posting expenses, completing reconciliations, closing and reopening
	// periods, and applying the ledger backfill. Kept apart from CanCreateEntries so the
	// person who records an entry is not the only one who can make it final.
	CanApproveEntries bool
	CanViewReports    bool
	CanManageContacts bool
}

// GetRolePermissions returns permissions for a given role
func GetRolePermissions(role string) RolePermissions {
	switch role {
	case RoleOwner, RoleAdmin:
		return RolePermissions{
			CanManageUsers:    true,
			CanManageSettings: true,
			CanCreateEntries:  true,
			CanApproveEntries: true,
			CanViewReports:    true,
			CanManageContacts: true,
		}
	case RoleAccountant:
		return RolePermissions{
			CanManageUsers:    false,
			CanManageSettings: false,
			CanCreateEntries:  true,
			CanViewReports:    true,
			CanManageContacts: true,
		}
	case RoleViewer:
		return RolePermissions{
			CanManageUsers:    false,
			CanManageSettings: false,
			CanCreateEntries:  false,
			CanViewReports:    true,
			CanManageContacts: false,
		}
	default:
		return RolePermissions{} // No permissions for unknown roles
	}
}

// CreateTenantRequest is the request to create a new tenant
type CreateTenantRequest struct {
	Name     string          `json:"name"`
	Slug     string          `json:"slug"`
	Settings *TenantSettings `json:"settings,omitempty"`
	OwnerID  string          `json:"-"`
	// OnlyFirm refuses creation once the installation has any firm.
	OnlyFirm bool    `json:"-"`
	Vertical *string `json:"vertical,omitempty"`
}

// UpdateTenantRequest is the request to update a tenant's settings
// AIOn reports whether the workspace allows AI. An unset switch means on.
func (s TenantSettings) AIOn() bool { return s.AIEnabled == nil || *s.AIEnabled }

// ChatAgentOn reports the workspace's switch for one chat agent. An unset agent means on.
// It does not include the AI off switch, which callers check separately.
func (s TenantSettings) ChatAgentOn(agentID string) bool {
	enabled, set := s.ChatAgents[agentID]
	return !set || enabled
}

type ChatAgentUpdate struct {
	ID      string `json:"id"`
	Enabled *bool  `json:"enabled"`
}

type UpdateTenantRequest struct {
	FinanceAssistantProvider *bool            `json:"finance_assistant_provider,omitempty"`
	ChatRetentionDays        *int             `json:"chat_retention_days,omitempty"`
	ChatAgent                *ChatAgentUpdate `json:"chat_agent,omitempty"`
	AIEnabled                *bool            `json:"ai_enabled,omitempty"`
	Name                     *string          `json:"name,omitempty"`
	Settings                 *TenantSettings  `json:"settings,omitempty"`
	Vertical                 *string          `json:"vertical,omitempty"`
}

// UnmarshalJSON records which of matter_label, matter_label_plural and practice_description
// were sent as "", since an omitempty string cannot tell that from omitted.
func (r *UpdateTenantRequest) UnmarshalJSON(b []byte) error {
	type plain UpdateTenantRequest
	if err := json.Unmarshal(b, (*plain)(r)); err != nil {
		return err
	}
	if r.Settings == nil {
		return nil
	}
	// Other settings keys are not all strings, so read only the three that matter.
	var keys struct {
		Settings map[string]json.RawMessage `json:"settings"`
	}
	if err := json.Unmarshal(b, &keys); err != nil {
		return err
	}
	for _, k := range []string{"matter_label", "matter_label_plural", "practice_description"} {
		var v *string
		if err := json.Unmarshal(keys.Settings[k], &v); err == nil && v != nil && strings.TrimSpace(*v) == "" {
			r.Settings.ClearPractice = append(r.Settings.ClearPractice, k)
		}
	}
	return nil
}

// CreateUserRequest is the request to create a new user
type CreateUserRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
}

// ErrInvalidFirstOwner marks first-owner input that failed validation before any write.
var ErrInvalidFirstOwner = fmt.Errorf("invalid first owner request")

// CreateFirstOwnerRequest creates the installation's first owner and firm together
type CreateFirstOwnerRequest struct {
	CreateUserRequest
	FirmName string `json:"firm_name"`
}

// UserWithTenants represents a user with their tenant memberships
type UserWithTenants struct {
	User
	Tenants []TenantMembership `json:"tenants"`
}

// TenantMembership represents a user's membership in a tenant
type TenantMembership struct {
	Tenant    Tenant `json:"tenant"`
	Role      string `json:"role"`
	IsDefault bool   `json:"is_default"`
}

// UserInvitation represents a pending invitation to join a tenant
type UserInvitation struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"tenant_id"`
	TenantName string     `json:"tenant_name,omitempty"`
	Email      string     `json:"email"`
	Role       string     `json:"role"`
	InvitedBy  string     `json:"invited_by"`
	Token      string     `json:"-"` // Never expose token in JSON
	ExpiresAt  time.Time  `json:"expires_at"`
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// CreateInvitationRequest is the request to invite a user
type CreateInvitationRequest struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

// AcceptInvitationRequest is the request to accept an invitation
type AcceptInvitationRequest struct {
	Token    string `json:"token"`
	Password string `json:"password,omitempty"` // Required if user doesn't exist
	Name     string `json:"name,omitempty"`     // Required if user doesn't exist
}

// ValidRoles returns the list of valid roles for invitations
func ValidRoles() []string {
	return []string{RoleAdmin, RoleAccountant, RoleViewer}
}

// IsValidRole checks if a role is valid for invitation
func IsValidRole(role string) bool {
	for _, r := range ValidRoles() {
		if r == role {
			return true
		}
	}
	return false
}
