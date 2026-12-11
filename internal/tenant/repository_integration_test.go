//go:build integration

package tenant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/testutil"
)

func TestGORMRepository_CreateAndGetTenant(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create a user first (owner)
	ownerID := uuid.New().String()
	ownerEmail := "owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	// Schema name must start with letter to avoid SQL identifier issues
	schemaName := "test_create_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Test Tenant",
		Slug:       "test-tenant-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Get the tenant
	retrieved, err := repo.GetTenant(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("GetTenant failed: %v", err)
	}

	if retrieved.Name != tenant.Name {
		t.Errorf("expected name %s, got %s", tenant.Name, retrieved.Name)
	}
	if retrieved.Slug != tenant.Slug {
		t.Errorf("expected slug %s, got %s", tenant.Slug, retrieved.Slug)
	}
}

func TestGORMRepository_GetTenantBySlug(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create a user first
	ownerID := uuid.New().String()
	ownerEmail := "slug-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_slug_" + tenantID[:8]
	slug := "slug-test-" + uuid.New().String()[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Slug Test Tenant",
		Slug:       slug,
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Get by slug
	retrieved, err := repo.GetTenantBySlug(ctx, slug)
	if err != nil {
		t.Fatalf("GetTenantBySlug failed: %v", err)
	}

	if retrieved.ID != tenant.ID {
		t.Errorf("expected ID %s, got %s", tenant.ID, retrieved.ID)
	}
}

func TestGORMRepository_UserTenantOperations(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner user
	ownerID := uuid.New().String()
	ownerEmail := "ops-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	// Create second user
	userID := uuid.New().String()
	userEmail := "ops-user-" + uuid.New().String()[:8] + "@example.com"
	_, err = pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'User', NOW(), NOW())
	`, userID, userEmail)
	if err != nil {
		t.Fatalf("failed to create user: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_userops_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "User Ops Tenant",
		Slug:       "user-ops-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Add user to tenant
	err = repo.AddUserToTenant(ctx, tenant.ID, userID, RoleAccountant)
	if err != nil {
		t.Fatalf("AddUserToTenant failed: %v", err)
	}

	// Get user role
	role, err := repo.GetUserRole(ctx, tenant.ID, userID)
	if err != nil {
		t.Fatalf("GetUserRole failed: %v", err)
	}
	if role != RoleAccountant {
		t.Errorf("expected role %s, got %s", RoleAccountant, role)
	}

	// Update role
	err = repo.UpdateTenantUserRole(ctx, tenant.ID, userID, RoleAdmin)
	if err != nil {
		t.Fatalf("UpdateTenantUserRole failed: %v", err)
	}

	// Verify role update
	role, err = repo.GetUserRole(ctx, tenant.ID, userID)
	if err != nil {
		t.Fatalf("GetUserRole failed: %v", err)
	}
	if role != RoleAdmin {
		t.Errorf("expected role %s, got %s", RoleAdmin, role)
	}

	// List tenant users
	users, err := repo.ListTenantUsers(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("ListTenantUsers failed: %v", err)
	}
	if len(users) < 2 { // owner + user
		t.Errorf("expected at least 2 users, got %d", len(users))
	}

	// List user tenants
	tenants, err := repo.ListUserTenants(ctx, userID)
	if err != nil {
		t.Fatalf("ListUserTenants failed: %v", err)
	}
	if len(tenants) < 1 {
		t.Errorf("expected at least 1 tenant, got %d", len(tenants))
	}

	// Remove user from tenant
	err = repo.RemoveTenantUser(ctx, tenant.ID, userID)
	if err != nil {
		t.Fatalf("RemoveTenantUser failed: %v", err)
	}

	// Verify removal
	_, err = repo.GetUserRole(ctx, tenant.ID, userID)
	if err == nil {
		t.Error("expected error after removing user")
	}
}

func TestGORMRepository_CreateAndGetUser(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	user := &User{
		ID:           uuid.New().String(),
		Email:        "new-user-" + uuid.New().String()[:8] + "@example.com",
		PasswordHash: "hashed_password",
		Name:         "New User",
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	err := repo.CreateUser(ctx, user)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Get by email
	byEmail, err := repo.GetUserByEmail(ctx, user.Email)
	if err != nil {
		t.Fatalf("GetUserByEmail failed: %v", err)
	}
	if byEmail.ID != user.ID {
		t.Errorf("expected ID %s, got %s", user.ID, byEmail.ID)
	}

	// Get by ID
	byID, err := repo.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if byID.Email != user.Email {
		t.Errorf("expected email %s, got %s", user.Email, byID.Email)
	}
}

func TestGORMRepository_TenantAuditEvents(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	ownerID := uuid.New().String()
	ownerEmail := "owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)
	tenantID := uuid.New().String()
	tenantRecord := &Tenant{
		ID:         tenantID,
		Name:       "Audit Tenant",
		Slug:       "audit-" + tenantID[:8],
		SchemaName: "audit_" + tenantID[:8],
		Settings:   settings,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	if err := repo.CreateTenant(ctx, tenantRecord, settingsJSON, ownerID, false); err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	oldEvent := &TenantAuditEvent{
		ID:          uuid.New().String(),
		TenantID:    tenantID,
		ActorUserID: ownerID,
		Action:      AuditActionInvitationCreated,
		TargetType:  AuditTargetInvitation,
		TargetID:    "inv-1",
		TargetEmail: "invitee@example.com",
		Metadata:    map[string]string{"role": RoleViewer},
		CreatedAt:   time.Now().Add(-1 * time.Hour),
	}
	newEvent := &TenantAuditEvent{
		ID:          uuid.New().String(),
		TenantID:    tenantID,
		ActorUserID: ownerID,
		Action:      AuditActionInvitationRevoked,
		TargetType:  AuditTargetInvitation,
		TargetID:    "inv-1",
		Metadata:    map[string]string{},
		CreatedAt:   time.Now(),
	}

	if err := repo.CreateTenantAuditEvent(ctx, oldEvent); err != nil {
		t.Fatalf("CreateTenantAuditEvent failed: %v", err)
	}
	if err := repo.CreateTenantAuditEvent(ctx, newEvent); err != nil {
		t.Fatalf("CreateTenantAuditEvent failed: %v", err)
	}

	events, err := repo.ListTenantAuditEvents(ctx, tenantID, 1)
	if err != nil {
		t.Fatalf("ListTenantAuditEvents failed: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Action != AuditActionInvitationRevoked {
		t.Fatalf("expected latest event first, got %s", events[0].Action)
	}
	if events[0].ActorUserID != ownerID {
		t.Fatalf("expected actor %s, got %s", ownerID, events[0].ActorUserID)
	}

	events, err = repo.ListTenantAuditEvents(ctx, tenantID, 10)
	if err != nil {
		t.Fatalf("ListTenantAuditEvents failed: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[1].TargetEmail != "invitee@example.com" {
		t.Fatalf("expected target email to round trip, got %q", events[1].TargetEmail)
	}
	if events[1].Metadata["role"] != RoleViewer {
		t.Fatalf("expected metadata to round trip, got %#v", events[1].Metadata)
	}
}

func TestGORMRepository_CompleteOnboarding(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerID := uuid.New().String()
	ownerEmail := "onboard-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_onboard_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Onboarding Tenant",
		Slug:       "onboard-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Complete onboarding
	err = repo.CompleteOnboarding(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("CompleteOnboarding failed: %v", err)
	}

	// Verify onboarding completed
	retrieved, err := repo.GetTenant(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("GetTenant failed: %v", err)
	}

	if !retrieved.OnboardingCompleted {
		t.Error("expected onboarding to be complete")
	}
}

func TestGORMRepository_InvitationFlow(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerID := uuid.New().String()
	ownerEmail := "invite-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_invite_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Invitation Tenant",
		Slug:       "invite-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Create invitation
	token := uuid.New().String()
	invitation := &UserInvitation{
		ID:        uuid.New().String(),
		TenantID:  tenant.ID,
		Email:     "invited-" + uuid.New().String()[:8] + "@example.com",
		Role:      RoleAccountant,
		Token:     token,
		ExpiresAt: time.Now().Add(24 * time.Hour),
		InvitedBy: ownerID,
		CreatedAt: time.Now(),
	}

	err = repo.CreateInvitation(ctx, invitation)
	if err != nil {
		t.Fatalf("CreateInvitation failed: %v", err)
	}

	// Get invitation by token
	retrieved, err := repo.GetInvitationByToken(ctx, token)
	if err != nil {
		t.Fatalf("GetInvitationByToken failed: %v", err)
	}
	if retrieved.Email != invitation.Email {
		t.Errorf("expected email %s, got %s", invitation.Email, retrieved.Email)
	}

	// List invitations
	invitations, err := repo.ListInvitations(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("ListInvitations failed: %v", err)
	}
	if len(invitations) < 1 {
		t.Errorf("expected at least 1 invitation, got %d", len(invitations))
	}

	// Revoke invitation
	err = repo.RevokeInvitation(ctx, tenant.ID, invitation.ID)
	if err != nil {
		t.Fatalf("RevokeInvitation failed: %v", err)
	}
}

func TestGORMRepository_CheckUserIsMember(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerEmail := "member-check-" + uuid.New().String()[:8] + "@example.com"
	ownerID := uuid.New().String()
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_member_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Member Check Tenant",
		Slug:       "member-check-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Check if owner is member
	isMember, err := repo.CheckUserIsMember(ctx, tenant.ID, ownerEmail)
	if err != nil {
		t.Fatalf("CheckUserIsMember failed: %v", err)
	}
	if !isMember {
		t.Error("expected owner to be a member")
	}

	// Check non-member
	isMember, err = repo.CheckUserIsMember(ctx, tenant.ID, "nonexistent@example.com")
	if err != nil {
		t.Fatalf("CheckUserIsMember failed: %v", err)
	}
	if isMember {
		t.Error("expected non-existent user to not be a member")
	}
}

func TestGORMRepository_DeleteTenant(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerID := uuid.New().String()
	ownerEmail := "delete-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_delete_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Delete Test Tenant",
		Slug:       "delete-test-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Acquire advisory lock to prevent deadlocks with parallel test cleanup
	// Use same lock key as testutil cleanup (12345678)
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("failed to acquire connection: %v", err)
	}
	defer conn.Release()

	_, err = conn.Exec(ctx, "SELECT pg_advisory_lock($1)", 12345678)
	if err != nil {
		t.Fatalf("failed to acquire advisory lock: %v", err)
	}
	defer func() { _, _ = conn.Exec(ctx, "SELECT pg_advisory_unlock($1)", 12345678) }()

	// Delete the tenant (pass both tenantID and schemaName)
	err = repo.DeleteTenant(ctx, tenant.ID, tenant.SchemaName)
	if err != nil {
		t.Fatalf("DeleteTenant failed: %v", err)
	}

	// Verify tenant is deleted
	_, err = repo.GetTenant(ctx, tenant.ID)
	if err == nil {
		t.Error("expected error when getting deleted tenant")
	}
}

func TestGORMRepository_RemoveUserFromTenant(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerID := uuid.New().String()
	ownerEmail := "remove-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	// Create user to remove
	userID := uuid.New().String()
	userEmail := "remove-user-" + uuid.New().String()[:8] + "@example.com"
	_, err = pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'User', NOW(), NOW())
	`, userID, userEmail)
	if err != nil {
		t.Fatalf("failed to create user: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_remove_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Remove User Tenant",
		Slug:       "remove-user-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Add user to tenant
	err = repo.AddUserToTenant(ctx, tenant.ID, userID, RoleAccountant)
	if err != nil {
		t.Fatalf("AddUserToTenant failed: %v", err)
	}

	// Remove user from tenant
	err = repo.RemoveUserFromTenant(ctx, tenant.ID, userID)
	if err != nil {
		t.Fatalf("RemoveUserFromTenant failed: %v", err)
	}

	// Verify user is removed
	_, err = repo.GetUserRole(ctx, tenant.ID, userID)
	if err == nil {
		t.Error("expected error when getting role for removed user")
	}
}

func TestGORMRepository_AcceptInvitation(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerID := uuid.New().String()
	ownerEmail := "accept-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_accept_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Accept Invitation Tenant",
		Slug:       "accept-invite-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Create invitation
	token := uuid.New().String()
	invitedEmail := "invited-accept-" + uuid.New().String()[:8] + "@example.com"
	invitation := &UserInvitation{
		ID:        uuid.New().String(),
		TenantID:  tenant.ID,
		Email:     invitedEmail,
		Role:      RoleAccountant,
		Token:     token,
		ExpiresAt: time.Now().Add(24 * time.Hour),
		InvitedBy: ownerID,
		CreatedAt: time.Now(),
	}

	err = repo.CreateInvitation(ctx, invitation)
	if err != nil {
		t.Fatalf("CreateInvitation failed: %v", err)
	}

	// Accept the invitation with createUser=true (new user flow)
	newUserID := uuid.New().String()
	err = repo.AcceptInvitation(ctx, invitation, newUserID, "hashedpassword123", "New User", true)
	if err != nil {
		t.Fatalf("AcceptInvitation failed: %v", err)
	}

	// Verify user is now a member
	role, err := repo.GetUserRole(ctx, tenant.ID, newUserID)
	if err != nil {
		t.Fatalf("GetUserRole failed: %v", err)
	}
	if role != RoleAccountant {
		t.Errorf("expected role %s, got %s", RoleAccountant, role)
	}

	// Verify invitation is marked as accepted
	retrieved, err := repo.GetInvitationByToken(ctx, token)
	if err != nil {
		t.Fatalf("GetInvitationByToken failed: %v", err)
	}
	if retrieved.AcceptedAt == nil {
		t.Error("expected AcceptedAt to be set after accepting invitation")
	}

	// Verify user was created
	user, err := repo.GetUserByEmail(ctx, invitedEmail)
	if err != nil {
		t.Fatalf("GetUserByEmail failed: %v", err)
	}
	if user.Name != "New User" {
		t.Errorf("expected user name 'New User', got '%s'", user.Name)
	}
}

func TestGORMRepository_AcceptInvitation_ExistingUser(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerID := uuid.New().String()
	ownerEmail := "accept-existing-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_accept_ex_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Accept Existing User Tenant",
		Slug:       "accept-exist-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Create existing user who will accept invitation
	existingUserID := uuid.New().String()
	existingEmail := "existing-user-" + uuid.New().String()[:8] + "@example.com"
	_, err = pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Existing User', NOW(), NOW())
	`, existingUserID, existingEmail)
	if err != nil {
		t.Fatalf("failed to create existing user: %v", err)
	}

	// Create invitation
	token := uuid.New().String()
	invitation := &UserInvitation{
		ID:        uuid.New().String(),
		TenantID:  tenant.ID,
		Email:     existingEmail,
		Role:      RoleAdmin,
		Token:     token,
		ExpiresAt: time.Now().Add(24 * time.Hour),
		InvitedBy: ownerID,
		CreatedAt: time.Now(),
	}

	err = repo.CreateInvitation(ctx, invitation)
	if err != nil {
		t.Fatalf("CreateInvitation failed: %v", err)
	}

	// Accept the invitation with createUser=false (existing user flow)
	err = repo.AcceptInvitation(ctx, invitation, existingUserID, "", "", false)
	if err != nil {
		t.Fatalf("AcceptInvitation failed: %v", err)
	}

	// Verify user is now a member with correct role
	role, err := repo.GetUserRole(ctx, tenant.ID, existingUserID)
	if err != nil {
		t.Fatalf("GetUserRole failed: %v", err)
	}
	if role != RoleAdmin {
		t.Errorf("expected role %s, got %s", RoleAdmin, role)
	}
}

func TestGORMRepository_GetTenant_NotFound(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	_, err := repo.GetTenant(ctx, uuid.New().String())
	if err == nil {
		t.Error("expected error when getting non-existent tenant")
	}
}

func TestGORMRepository_GetTenantBySlug_NotFound(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	_, err := repo.GetTenantBySlug(ctx, "non-existent-slug-"+uuid.New().String()[:8])
	if err == nil {
		t.Error("expected error when getting tenant by non-existent slug")
	}
}

func TestGORMRepository_GetUserByEmail_NotFound(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	_, err := repo.GetUserByEmail(ctx, "nonexistent-"+uuid.New().String()[:8]+"@example.com")
	if err == nil {
		t.Error("expected error when getting non-existent user by email")
	}
}

func TestGORMRepository_GetUserByID_NotFound(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	_, err := repo.GetUserByID(ctx, uuid.New().String())
	if err == nil {
		t.Error("expected error when getting non-existent user by ID")
	}
}

func TestGORMRepository_GetInvitationByToken_NotFound(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	_, err := repo.GetInvitationByToken(ctx, uuid.New().String())
	if err == nil {
		t.Error("expected error when getting invitation by non-existent token")
	}
}

func TestGORMRepository_CreateUser_DuplicateEmail(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	email := "duplicate-" + uuid.New().String()[:8] + "@example.com"

	// Create first user
	user1 := &User{
		ID:           uuid.New().String(),
		Email:        email,
		PasswordHash: "hashed_password",
		Name:         "First User",
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	err := repo.CreateUser(ctx, user1)
	if err != nil {
		t.Fatalf("CreateUser (first) failed: %v", err)
	}

	// Clean up the user after test
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.users WHERE id = $1", user1.ID)
	})

	// Try to create second user with same email
	user2 := &User{
		ID:           uuid.New().String(),
		Email:        email,
		PasswordHash: "hashed_password2",
		Name:         "Second User",
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	err = repo.CreateUser(ctx, user2)
	if err != ErrEmailExists {
		t.Errorf("expected ErrEmailExists, got %v", err)
	}
}

func TestGORMRepository_CreateUser_WithIsActive(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	user := &User{
		ID:           uuid.New().String(),
		Email:        "active-" + uuid.New().String()[:8] + "@example.com",
		PasswordHash: "hashed_password",
		Name:         "Active User",
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	err := repo.CreateUser(ctx, user)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Verify user is active
	retrieved, err := repo.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if !retrieved.IsActive {
		t.Error("expected user to be active")
	}
}

func TestGORMRepository_RemoveUserFromTenant_NotFound(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Try to remove a user that doesn't exist in the tenant
	err := repo.RemoveUserFromTenant(ctx, uuid.New().String(), uuid.New().String())
	if err != ErrUserNotInTenant {
		t.Errorf("expected ErrUserNotInTenant, got: %v", err)
	}
}

func TestGORMRepository_RevokeInvitation_NotFound(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Try to revoke a non-existent invitation
	err := repo.RevokeInvitation(ctx, uuid.New().String(), uuid.New().String())
	if err == nil {
		t.Error("expected error for non-existent invitation")
	}
	// Error message should indicate invitation not found
	if err != nil && err.Error() != "invitation not found or already accepted" {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestGORMRepository_ListTenantUsers_Empty(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerID := uuid.New().String()
	ownerEmail := "owner-empty-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_empty_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Empty Users Tenant",
		Slug:       "empty-users-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Remove the owner from tenant_users to test empty list
	_, err = pool.Exec(ctx, "DELETE FROM tenant_users WHERE tenant_id = $1", tenantID)
	if err != nil {
		t.Fatalf("failed to remove users: %v", err)
	}

	// List users - should return empty slice
	users, err := repo.ListTenantUsers(ctx, tenantID)
	if err != nil {
		t.Fatalf("ListTenantUsers failed: %v", err)
	}
	if len(users) != 0 {
		t.Errorf("expected 0 users, got %d", len(users))
	}
}

func TestGORMRepository_ListInvitations_Empty(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// List invitations for non-existent tenant - should return empty slice
	invitations, err := repo.ListInvitations(ctx, uuid.New().String())
	if err != nil {
		t.Fatalf("ListInvitations failed: %v", err)
	}
	if len(invitations) != 0 {
		t.Errorf("expected 0 invitations, got %d", len(invitations))
	}
}

func TestGORMRepository_GetUserRole_NotInTenant(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Get role for user not in tenant
	_, err := repo.GetUserRole(ctx, uuid.New().String(), uuid.New().String())
	if err != ErrUserNotInTenant {
		t.Errorf("expected ErrUserNotInTenant, got: %v", err)
	}
}

func TestGORMRepository_GetUserRole_InactiveMembership(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	testTenant := testutil.CreateTestTenant(t, pool)
	userID := testutil.CreateTestUser(t, pool, "tenant-role-inactive@example.com")
	testutil.AddUserToTenant(t, pool, testTenant.ID, userID, RoleViewer)

	if err := repo.SetTenantUserActive(ctx, testTenant.ID, userID, false); err != nil {
		t.Fatalf("SetTenantUserActive failed: %v", err)
	}

	_, err := repo.GetUserRole(ctx, testTenant.ID, userID)
	if err != ErrUserNotInTenant {
		t.Fatalf("expected ErrUserNotInTenant for inactive membership, got %v", err)
	}

	membership, err := repo.GetTenantUser(ctx, testTenant.ID, userID)
	if err != nil {
		t.Fatalf("GetTenantUser failed: %v", err)
	}
	if membership.IsActive {
		t.Fatal("expected inactive membership to remain readable through GetTenantUser")
	}
}

func TestGORMRepository_CheckUserIsMember_False(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Check membership for non-existent relationship
	isMember, err := repo.CheckUserIsMember(ctx, uuid.New().String(), uuid.New().String())
	if err != nil {
		t.Fatalf("CheckUserIsMember failed: %v", err)
	}
	if isMember {
		t.Error("expected false for non-member")
	}
}

func TestGORMRepository_UpdateTenantUserRole(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerID := uuid.New().String()
	ownerEmail := "role-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	// Create user to update role
	userID := uuid.New().String()
	userEmail := "role-user-" + uuid.New().String()[:8] + "@example.com"
	_, err = pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'User', NOW(), NOW())
	`, userID, userEmail)
	if err != nil {
		t.Fatalf("failed to create user: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_role_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Role Update Tenant",
		Slug:       "role-update-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Add user as accountant
	err = repo.AddUserToTenant(ctx, tenant.ID, userID, RoleAccountant)
	if err != nil {
		t.Fatalf("AddUserToTenant failed: %v", err)
	}

	// Update role to admin
	err = repo.UpdateTenantUserRole(ctx, tenant.ID, userID, RoleAdmin)
	if err != nil {
		t.Fatalf("UpdateTenantUserRole failed: %v", err)
	}

	// Verify role was updated
	role, err := repo.GetUserRole(ctx, tenant.ID, userID)
	if err != nil {
		t.Fatalf("GetUserRole failed: %v", err)
	}
	if role != RoleAdmin {
		t.Errorf("expected role %s, got %s", RoleAdmin, role)
	}
}

func TestGORMRepository_RemoveTenantUser(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Create owner
	ownerID := uuid.New().String()
	ownerEmail := "remove2-owner-" + uuid.New().String()[:8] + "@example.com"
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'Owner', NOW(), NOW())
	`, ownerID, ownerEmail)
	if err != nil {
		t.Fatalf("failed to create owner: %v", err)
	}

	// Create user to remove
	userID := uuid.New().String()
	userEmail := "remove2-user-" + uuid.New().String()[:8] + "@example.com"
	_, err = pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, name, created_at, updated_at)
		VALUES ($1, $2, 'hash', 'User', NOW(), NOW())
	`, userID, userEmail)
	if err != nil {
		t.Fatalf("failed to create user: %v", err)
	}

	settings := DefaultSettings()
	settingsJSON, _ := json.Marshal(settings)

	tenantID := uuid.New().String()
	schemaName := "test_remove2_" + tenantID[:8]
	tenant := &Tenant{
		ID:         tenantID,
		Name:       "Remove User 2 Tenant",
		Slug:       "remove-user2-" + uuid.New().String()[:8],
		SchemaName: schemaName,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	err = repo.CreateTenant(ctx, tenant, settingsJSON, ownerID, false)
	if err != nil {
		t.Fatalf("CreateTenant failed: %v", err)
	}

	// Add user to tenant
	err = repo.AddUserToTenant(ctx, tenant.ID, userID, RoleAccountant)
	if err != nil {
		t.Fatalf("AddUserToTenant failed: %v", err)
	}

	// Remove using RemoveTenantUser (different from RemoveUserFromTenant)
	err = repo.RemoveTenantUser(ctx, tenant.ID, userID)
	if err != nil {
		t.Fatalf("RemoveTenantUser failed: %v", err)
	}

	// Verify user was removed
	isMember, err := repo.CheckUserIsMember(ctx, tenant.ID, userID)
	if err != nil {
		t.Fatalf("CheckUserIsMember failed: %v", err)
	}
	if isMember {
		t.Error("expected user to not be a member after removal")
	}
}

func TestGORMRepository_CreateFirstUser_ClosedOnceUsersExist(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	existing := &User{
		ID:           uuid.New().String(),
		Email:        "first-user-guard-" + uuid.New().String()[:8] + "@example.com",
		PasswordHash: "hash",
		Name:         "Existing",
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := repo.CreateUser(ctx, existing); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.users WHERE id = $1", existing.ID)
	})

	hasUsers, err := repo.HasUsers(ctx)
	if err != nil || !hasUsers {
		t.Fatalf("HasUsers = %v, %v; want true, nil", hasUsers, err)
	}

	second := &User{
		ID:           uuid.New().String(),
		Email:        "first-user-guard-" + uuid.New().String()[:8] + "@example.com",
		PasswordHash: "hash",
		Name:         "Second",
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := repo.CreateFirstUser(ctx, second); err != ErrRegistrationClosed {
		t.Fatalf("CreateFirstUser err = %v; want ErrRegistrationClosed", err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE id = $1", second.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("second user persisted: count=%d err=%v", count, err)
	}
}

// The installation's first account administers it; later accounts do not.
func TestGORMRepository_FirstAccountIsInstanceOperator(t *testing.T) {
	// Its own database: "first account" needs an installation with no users.
	pool := testutil.NewIsolatedDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	newUser := func(name string) *User {
		return &User{ID: uuid.New().String(), Email: name + "-" + uuid.New().String()[:8] + "@example.com", PasswordHash: "hash", Name: name, IsActive: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	}
	first := newUser("first")
	if err := repo.CreateFirstUser(ctx, first); err != nil {
		t.Fatalf("CreateFirstUser: %v", err)
	}
	later := newUser("later")
	if err := repo.CreateUser(ctx, later); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	for _, tc := range []struct {
		user *User
		want bool
	}{{first, true}, {later, false}} {
		got, err := repo.GetUserByID(ctx, tc.user.ID)
		if err != nil || got.IsInstanceOperator != tc.want {
			t.Fatalf("%s operator = %v, %v; want %v", tc.user.Name, got, err, tc.want)
		}
	}
}

func TestGORMRepository_CreateTenantOnlyFirm(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	// The shared test database already has firms, so a single-firm create must refuse.
	testutil.CreateTestTenant(t, pool)
	slug := "only-" + uuid.New().String()[:8]
	err := repo.CreateTenant(ctx, &Tenant{ID: uuid.New().String(), Name: "Second", Slug: slug, SchemaName: "tenant_" + strings.ReplaceAll(slug, "-", "_"), IsActive: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}, []byte(`{}`), "", true)
	if !errors.Is(err, ErrFirmExists) {
		t.Fatalf("CreateTenant(onlyFirm) err = %v, want ErrFirmExists", err)
	}
	if _, err := repo.GetTenantBySlug(ctx, slug); !errors.Is(err, ErrTenantNotFound) {
		t.Fatalf("refused firm was stored: %v", err)
	}
}
