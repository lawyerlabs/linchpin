package models

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Test base.go exports
func TestDecimalExports(t *testing.T) {
	// Test NewDecimal
	d := NewDecimal(decimal.NewFromInt(100))
	if d.Decimal.IntPart() != 100 {
		t.Errorf("expected 100, got %d", d.Decimal.IntPart())
	}

	// Test NewDecimalFromFloat
	df := NewDecimalFromFloat(123.45)
	if df.Decimal.InexactFloat64() != 123.45 {
		t.Errorf("expected 123.45, got %f", df.Decimal.InexactFloat64())
	}

	// Test NewDecimalFromString
	ds, err := NewDecimalFromString("999.99")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ds.Decimal.String() != "999.99" {
		t.Errorf("expected 999.99, got %s", ds.Decimal.String())
	}

	// Test DecimalZero
	if !DecimalZero().Decimal.IsZero() {
		t.Error("DecimalZero should be zero")
	}
}

func TestTenantModel(t *testing.T) {
	now := time.Now()
	m := TenantModel{
		ID:        "test-id",
		TenantID:  "tenant-id",
		CreatedAt: now,
		UpdatedAt: now,
	}

	if m.ID != "test-id" {
		t.Errorf("expected test-id, got %s", m.ID)
	}
	if m.TenantID != "tenant-id" {
		t.Errorf("expected tenant-id, got %s", m.TenantID)
	}
}

func TestPublicModel(t *testing.T) {
	now := time.Now()
	m := PublicModel{
		ID:        "public-id",
		CreatedAt: now,
		UpdatedAt: now,
	}

	if m.ID != "public-id" {
		t.Errorf("expected public-id, got %s", m.ID)
	}
}

// Test contact.go
func TestContactType_Constants(t *testing.T) {
	tests := []struct {
		ct       ContactType
		expected string
	}{
		{ContactTypeCustomer, "CUSTOMER"},
		{ContactTypeSupplier, "SUPPLIER"},
		{ContactTypeBoth, "BOTH"},
	}

	for _, tt := range tests {
		if string(tt.ct) != tt.expected {
			t.Errorf("expected %s, got %s", tt.expected, string(tt.ct))
		}
	}
}

func TestContact_TableName(t *testing.T) {
	c := Contact{}
	if c.TableName() != "contacts" {
		t.Errorf("expected contacts, got %s", c.TableName())
	}
}

func TestContact_Fields(t *testing.T) {
	now := time.Now()
	c := Contact{
		ID:          "contact-id",
		TenantID:    "tenant-id",
		Code:        "C001",
		Name:        "Test Customer",
		ContactType: ContactTypeCustomer,
		RegCode:     "12345678",

		Email:        "test@example.com",
		Phone:        "+372 555 1234",
		AddressLine1: "Test Street 1",
		AddressLine2: "Apt 2",
		City:         "Toronto",
		PostalCode:   "10111",
		CountryCode:  "EE",

		IsActive:  true,
		Notes:     "Test notes",
		CreatedAt: now,
		UpdatedAt: now,
	}

	if c.ID != "contact-id" {
		t.Errorf("expected contact-id, got %s", c.ID)
	}
	if c.Name != "Test Customer" {
		t.Errorf("expected Test Customer, got %s", c.Name)
	}
	if c.ContactType != ContactTypeCustomer {
		t.Errorf("expected CUSTOMER, got %s", c.ContactType)
	}

}

// Test plugin.go types
func TestPluginState_Constants(t *testing.T) {
	tests := []struct {
		ps       PluginState
		expected string
	}{
		{PluginStateInstalled, "installed"},
		{PluginStateEnabled, "enabled"},
		{PluginStateDisabled, "disabled"},
		{PluginStateFailed, "failed"},
	}

	for _, tt := range tests {
		if string(tt.ps) != tt.expected {
			t.Errorf("expected %s, got %s", tt.expected, string(tt.ps))
		}
	}
}

func TestRepositoryType_Constants(t *testing.T) {
	tests := []struct {
		rt       RepositoryType
		expected string
	}{
		{RepoGitHub, "github"},
		{RepoGitLab, "gitlab"},
	}

	for _, tt := range tests {
		if string(tt.rt) != tt.expected {
			t.Errorf("expected %s, got %s", tt.expected, string(tt.rt))
		}
	}
}

func TestPluginRegistry_TableName(t *testing.T) {
	pr := PluginRegistry{}
	if pr.TableName() != "plugin_registries" {
		t.Errorf("expected plugin_registries, got %s", pr.TableName())
	}
}

func TestPlugin_TableName(t *testing.T) {
	p := Plugin{}
	if p.TableName() != "plugins" {
		t.Errorf("expected plugins, got %s", p.TableName())
	}
}

func TestTenantPlugin_TableName(t *testing.T) {
	tp := TenantPlugin{}
	if tp.TableName() != "tenant_plugins" {
		t.Errorf("expected tenant_plugins, got %s", tp.TableName())
	}
}

func TestPluginMigration_TableName(t *testing.T) {
	pm := PluginMigration{}
	if pm.TableName() != "plugin_migrations" {
		t.Errorf("expected plugin_migrations, got %s", pm.TableName())
	}
}

// Test tenant.go types
func TestTenant_TableName(t *testing.T) {
	tn := Tenant{}
	if tn.TableName() != "tenants" {
		t.Errorf("expected tenants, got %s", tn.TableName())
	}
}

func TestUser_TableName(t *testing.T) {
	u := User{}
	if u.TableName() != "users" {
		t.Errorf("expected users, got %s", u.TableName())
	}
}

func TestTenantUserModel_TableName(t *testing.T) {
	tu := TenantUserModel{}
	if tu.TableName() != "tenant_users" {
		t.Errorf("expected tenant_users, got %s", tu.TableName())
	}
}

func TestUserInvitation_TableName(t *testing.T) {
	ui := UserInvitation{}
	if ui.TableName() != "user_invitations" {
		t.Errorf("expected user_invitations, got %s", ui.TableName())
	}
}

func TestTenant_Fields(t *testing.T) {
	now := time.Now()
	tn := Tenant{
		ID:         "tenant-1",
		Name:       "Test Company",
		Slug:       "test-company",
		SchemaName: "tenant_test_company",
		IsActive:   true,
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	if tn.Name != "Test Company" {
		t.Errorf("expected Test Company, got %s", tn.Name)
	}
	if tn.SchemaName != "tenant_test_company" {
		t.Errorf("expected tenant_test_company, got %s", tn.SchemaName)
	}
}

func TestPlugin_Fields(t *testing.T) {
	now := time.Now()
	p := Plugin{
		ID:             uuid.New(),
		Name:           "test-plugin",
		DisplayName:    "Test Plugin",
		Version:        "1.0.0",
		Description:    "A test plugin",
		RepositoryURL:  "https://github.com/test/test-plugin",
		RepositoryType: RepoGitHub,
		State:          PluginStateInstalled,
		InstalledAt:    now,
		UpdatedAt:      now,
	}

	if p.DisplayName != "Test Plugin" {
		t.Errorf("expected Test Plugin, got %s", p.DisplayName)
	}
	if p.State != PluginStateInstalled {
		t.Errorf("expected installed, got %s", p.State)
	}
}

func TestUser_Fields(t *testing.T) {
	now := time.Now()
	u := User{
		ID:           "user-1",
		Email:        "test@example.com",
		PasswordHash: "hashed",
		Name:         "Test User",
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if u.Email != "test@example.com" {
		t.Errorf("expected test@example.com, got %s", u.Email)
	}
}

func TestTenantUserModel_Fields(t *testing.T) {
	now := time.Now()
	invitedBy := "user-0"
	tu := TenantUserModel{
		TenantID:  "tenant-1",
		UserID:    "user-1",
		Role:      "ADMIN",
		IsDefault: true,
		IsActive:  true,
		InvitedBy: &invitedBy,
		InvitedAt: &now,
		CreatedAt: now,
	}

	if tu.Role != "ADMIN" {
		t.Errorf("expected ADMIN, got %s", tu.Role)
	}
	if !tu.IsDefault {
		t.Error("expected IsDefault to be true")
	}
	if !tu.IsActive {
		t.Error("expected IsActive to be true")
	}
}

func TestUserInvitation_Fields(t *testing.T) {
	now := time.Now()
	ui := UserInvitation{
		ID:        "inv-1",
		TenantID:  "tenant-1",
		Email:     "invited@example.com",
		Role:      "MEMBER",
		InvitedBy: "user-1",
		Token:     "abc123",
		ExpiresAt: now.AddDate(0, 0, 7),
		CreatedAt: now,
	}

	if ui.Email != "invited@example.com" {
		t.Errorf("expected invited@example.com, got %s", ui.Email)
	}
}

func TestPluginRegistry_Fields(t *testing.T) {
	now := time.Now()
	pr := PluginRegistry{
		ID:          uuid.New(),
		Name:        "Official Registry",
		URL:         "https://plugins.example.com",
		Description: "Official plugin registry",
		IsOfficial:  true,
		IsActive:    true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if pr.Name != "Official Registry" {
		t.Errorf("expected Official Registry, got %s", pr.Name)
	}
}

func TestTenantPlugin_Fields(t *testing.T) {
	now := time.Now()
	tp := TenantPlugin{
		ID:        uuid.New(),
		TenantID:  uuid.New(),
		PluginID:  uuid.New(),
		IsEnabled: true,
		EnabledAt: &now,
		CreatedAt: now,
		UpdatedAt: now,
	}

	if !tp.IsEnabled {
		t.Error("expected IsEnabled to be true")
	}
}

func TestPluginMigration_Fields(t *testing.T) {
	now := time.Now()
	pm := PluginMigration{
		ID:        uuid.New(),
		PluginID:  uuid.New(),
		Version:   "1.0.0",
		Filename:  "001_initial.sql",
		AppliedAt: now,
		Checksum:  "abc123def456",
	}

	if pm.Version != "1.0.0" {
		t.Errorf("expected 1.0.0, got %s", pm.Version)
	}
}
