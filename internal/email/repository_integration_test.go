//go:build integration

package email

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

// contains is a helper to check if a string contains a substring
func contains(s, substr string) bool {
	return strings.Contains(s, substr)
}

// setupEmailTest creates a tenant with email tables provisioned by tenant bootstrap.
func setupEmailTest(t *testing.T) (*testutil.TestTenant, *GORMRepository, context.Context) {
	t.Helper()
	pool := testutil.SetupTestDB(t)
	tenant := testutil.CreateTestTenant(t, pool)
	repo := newEmailGORMRepository(t, pool)
	ctx := context.Background()

	return tenant, repo, ctx
}

func TestGORMRepository_TenantBootstrapCreatesEmailLog(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := testutil.CreateTestTenant(t, pool)
	ctx := context.Background()

	logTable, err := database.QualifiedTable(tenant.SchemaName, "email_log")
	if err != nil {
		t.Fatalf("qualified email_log table: %v", err)
	}

	var count int
	err = pool.QueryRow(ctx, "SELECT COUNT(*) FROM "+logTable).Scan(&count)
	if err != nil {
		t.Fatalf("email_log table not created by tenant bootstrap: %v", err)
	}
}

func TestGORMRepository_GetAndUpdateTenantSettings(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := testutil.CreateTestTenant(t, pool)
	repo := newEmailGORMRepository(t, pool)
	ctx := context.Background()

	// Get initial tenant settings
	settings, err := repo.GetTenantSettings(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("GetTenantSettings failed: %v", err)
	}

	if settings == nil {
		t.Error("expected non-nil settings")
	}

	// Update settings
	newSettings := []byte(`{"smtp":{"host":"smtp.example.com","port":587}}`)
	err = repo.UpdateTenantSettings(ctx, tenant.ID, newSettings)
	if err != nil {
		t.Fatalf("UpdateTenantSettings failed: %v", err)
	}

	// Verify update (check key content, not exact JSON string since PostgreSQL normalizes)
	updatedSettings, err := repo.GetTenantSettings(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("GetTenantSettings after update failed: %v", err)
	}

	// Parse and check that smtp host was saved
	if updatedSettings == nil {
		t.Error("expected non-nil updated settings")
	}
	settingsStr := string(updatedSettings)
	if !contains(settingsStr, "smtp.example.com") {
		t.Errorf("expected settings to contain 'smtp.example.com', got %s", settingsStr)
	}
}

func TestGORMRepository_GetTenantSettings_NotFound(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := newEmailGORMRepository(t, pool)
	ctx := context.Background()

	// Get settings for non-existent tenant
	_, err := repo.GetTenantSettings(ctx, uuid.New().String())
	if err != ErrSettingsNotFound {
		t.Errorf("expected ErrSettingsNotFound, got %v", err)
	}
}

func TestGORMRepository_UpdateTenantSettings_NonexistentTenant(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := newEmailGORMRepository(t, pool)
	ctx := context.Background()

	// Update settings for non-existent tenant (should not error, just no rows affected)
	newSettings := []byte(`{"smtp":{"host":"smtp.example.com"}}`)
	err := repo.UpdateTenantSettings(ctx, uuid.New().String(), newSettings)
	// This should not return an error, it just won't affect any rows
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestGORMRepository_EmailLogOperations(t *testing.T) {
	tenant, repo, ctx := setupEmailTest(t)

	// Create email log
	logID := uuid.New().String()
	log := &EmailLog{
		ID:             logID,
		TenantID:       tenant.ID,
		EmailType:      "INVOICE",
		RecipientEmail: "customer@example.com",
		RecipientName:  "Test Customer",
		Subject:        "Invoice #001",
		Status:         StatusPending,
		CreatedAt:      time.Now(),
	}

	err := repo.CreateEmailLog(ctx, tenant.SchemaName, log)
	if err != nil {
		t.Fatalf("CreateEmailLog failed: %v", err)
	}

	// Get email logs
	logs, err := repo.GetEmailLog(ctx, tenant.SchemaName, tenant.ID, 10)
	if err != nil {
		t.Fatalf("GetEmailLog failed: %v", err)
	}

	if len(logs) < 1 {
		t.Fatalf("expected at least 1 log entry, got %d", len(logs))
	}

	// Find our log entry
	var found *EmailLog
	for i := range logs {
		if logs[i].ID == logID {
			found = &logs[i]
			break
		}
	}

	if found == nil {
		t.Fatal("created log entry not found")
	}

	if found.RecipientEmail != log.RecipientEmail {
		t.Errorf("expected email %s, got %s", log.RecipientEmail, found.RecipientEmail)
	}
	if found.Status != StatusPending {
		t.Errorf("expected status PENDING, got %s", found.Status)
	}

	// Update email log status to SENT
	sentAt := time.Now()
	err = repo.UpdateEmailLogStatus(ctx, tenant.SchemaName, logID, StatusSent, &sentAt, "")
	if err != nil {
		t.Fatalf("UpdateEmailLogStatus failed: %v", err)
	}

	// Verify status update
	updatedLogs, err := repo.GetEmailLog(ctx, tenant.SchemaName, tenant.ID, 10)
	if err != nil {
		t.Fatalf("GetEmailLog after update failed: %v", err)
	}

	for _, l := range updatedLogs {
		if l.ID == logID {
			if l.Status != StatusSent {
				t.Errorf("expected status SENT, got %s", l.Status)
			}
			break
		}
	}

	// Update status with error
	err = repo.UpdateEmailLogStatus(ctx, tenant.SchemaName, logID, StatusFailed, nil, "SMTP connection error")
	if err != nil {
		t.Fatalf("UpdateEmailLogStatus with error failed: %v", err)
	}

	// Verify error was saved
	failedLogs, err := repo.GetEmailLog(ctx, tenant.SchemaName, tenant.ID, 10)
	if err != nil {
		t.Fatalf("GetEmailLog for failed status: %v", err)
	}

	for _, l := range failedLogs {
		if l.ID == logID {
			if l.Status != StatusFailed {
				t.Errorf("expected status FAILED, got %s", l.Status)
			}
			if l.ErrorMessage != "SMTP connection error" {
				t.Errorf("expected error message 'SMTP connection error', got '%s'", l.ErrorMessage)
			}
			break
		}
	}
}

func TestGORMRepository_GetEmailLog_Empty(t *testing.T) {
	tenant, repo, ctx := setupEmailTest(t)

	// Get email logs when none exist
	logs, err := repo.GetEmailLog(ctx, tenant.SchemaName, tenant.ID, 10)
	if err != nil {
		t.Fatalf("GetEmailLog failed: %v", err)
	}

	// Should return empty slice or nil when no logs exist
	if len(logs) != 0 {
		t.Errorf("expected 0 logs, got %d", len(logs))
	}
}

func TestGORMRepository_GetEmailLog_DefaultLimit(t *testing.T) {
	tenant, repo, ctx := setupEmailTest(t)

	// Create some email logs
	for i := 0; i < 5; i++ {
		log := &EmailLog{
			ID:             uuid.New().String(),
			TenantID:       tenant.ID,
			EmailType:      "INVOICE",
			RecipientEmail: "customer@example.com",
			RecipientName:  "Test Customer",
			Subject:        "Invoice #001",
			Status:         StatusPending,
			CreatedAt:      time.Now(),
		}
		if err := repo.CreateEmailLog(ctx, tenant.SchemaName, log); err != nil {
			t.Fatalf("CreateEmailLog failed: %v", err)
		}
	}

	// Get email logs with zero limit (should use default limit of 50)
	logs, err := repo.GetEmailLog(ctx, tenant.SchemaName, tenant.ID, 0)
	if err != nil {
		t.Fatalf("GetEmailLog with zero limit failed: %v", err)
	}

	if len(logs) != 5 {
		t.Errorf("expected 5 logs, got %d", len(logs))
	}

	// Get email logs with negative limit (should use default limit of 50)
	logs, err = repo.GetEmailLog(ctx, tenant.SchemaName, tenant.ID, -1)
	if err != nil {
		t.Fatalf("GetEmailLog with negative limit failed: %v", err)
	}

	if len(logs) != 5 {
		t.Errorf("expected 5 logs, got %d", len(logs))
	}
}

func TestGORMRepository_GetEmailLog_InvalidSchema(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := testutil.CreateTestTenant(t, pool)
	repo := newEmailGORMRepository(t, pool)
	ctx := context.Background()

	// Get email logs from non-existent schema - this tests the query error path
	_, err := repo.GetEmailLog(ctx, "nonexistent_schema_xyz", tenant.ID, 10)
	if err == nil {
		t.Error("expected error for nonexistent schema, got nil")
	}
}

func TestGORMRepository_CreateEmailLog_InvalidSchema(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := testutil.CreateTestTenant(t, pool)
	repo := newEmailGORMRepository(t, pool)
	ctx := context.Background()

	log := &EmailLog{
		ID:             uuid.New().String(),
		TenantID:       tenant.ID,
		EmailType:      "INVOICE",
		RecipientEmail: "customer@example.com",
		Subject:        "Test",
		Status:         StatusPending,
	}

	// Create email log in non-existent schema
	err := repo.CreateEmailLog(ctx, "nonexistent_schema_xyz", log)
	if err == nil {
		t.Error("expected error for nonexistent schema, got nil")
	}
}

func TestGORMRepository_UpdateEmailLogStatus_InvalidSchema(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	repo := newEmailGORMRepository(t, pool)
	ctx := context.Background()

	// Update status in non-existent schema
	err := repo.UpdateEmailLogStatus(ctx, "nonexistent_schema_xyz", uuid.New().String(), StatusSent, nil, "")
	if err == nil {
		t.Error("expected error for nonexistent schema, got nil")
	}
}

func TestGORMRepository_ParseAndMergeSMTPConfig(t *testing.T) {
	// Test ParseSMTPConfig - uses flat keys like smtp_host, smtp_port, etc.
	validJSON := []byte(`{"smtp_host":"mail.example.com","smtp_port":587,"smtp_username":"user","smtp_password":"pass","smtp_from_email":"noreply@example.com","smtp_from_name":"Test Company"}`)
	config, err := ParseSMTPConfig(validJSON)
	if err != nil {
		t.Fatalf("ParseSMTPConfig failed: %v", err)
	}

	if config.Host != "mail.example.com" {
		t.Errorf("expected host 'mail.example.com', got '%s'", config.Host)
	}
	if config.Port != 587 {
		t.Errorf("expected port 587, got %d", config.Port)
	}

	// Test MergeSMTPConfig
	update := &UpdateSMTPConfigRequest{
		Host: "updated.mail.com",
		Port: 465,
	}
	mergedJSON, err := MergeSMTPConfig(validJSON, update, nil)
	if err != nil {
		t.Fatalf("MergeSMTPConfig failed: %v", err)
	}

	// Parse the merged result to verify
	mergedConfig, err := ParseSMTPConfig(mergedJSON)
	if err != nil {
		t.Fatalf("ParseSMTPConfig on merged result failed: %v", err)
	}

	if mergedConfig.Host != "updated.mail.com" {
		t.Errorf("expected merged host 'updated.mail.com', got '%s'", mergedConfig.Host)
	}
	if mergedConfig.Port != 465 {
		t.Errorf("expected merged port 465, got %d", mergedConfig.Port)
	}
}

func TestParseSMTPConfig_InvalidJSON(t *testing.T) {
	// Test ParseSMTPConfig with invalid JSON
	invalidJSON := []byte(`{invalid json}`)
	_, err := ParseSMTPConfig(invalidJSON)
	if err == nil {
		t.Error("expected error for invalid JSON, got nil")
	}
}

func TestParseSMTPConfig_EmptySettings(t *testing.T) {
	// Test ParseSMTPConfig with empty settings
	emptyJSON := []byte(`{}`)
	config, err := ParseSMTPConfig(emptyJSON)
	if err != nil {
		t.Fatalf("ParseSMTPConfig failed: %v", err)
	}

	// Should have default values
	if config.Port != 587 {
		t.Errorf("expected default port 587, got %d", config.Port)
	}
	if config.UseTLS != true {
		t.Error("expected default UseTLS to be true")
	}
	if config.Host != "" {
		t.Errorf("expected empty host, got '%s'", config.Host)
	}
}

func TestParseSMTPConfig_AllFields(t *testing.T) {
	// Test ParseSMTPConfig with all fields
	fullJSON := []byte(`{
		"smtp_host": "smtp.example.com",
		"smtp_port": 465,
		"smtp_username": "testuser",
		"smtp_password": "testpass",
		"smtp_from_email": "from@example.com",
		"smtp_from_name": "From Name",
		"smtp_use_tls": false
	}`)
	config, err := ParseSMTPConfig(fullJSON)
	if err != nil {
		t.Fatalf("ParseSMTPConfig failed: %v", err)
	}

	if config.Host != "smtp.example.com" {
		t.Errorf("expected host 'smtp.example.com', got '%s'", config.Host)
	}
	if config.Port != 465 {
		t.Errorf("expected port 465, got %d", config.Port)
	}
	if config.Username != "testuser" {
		t.Errorf("expected username 'testuser', got '%s'", config.Username)
	}
	if config.Password != "" {
		t.Errorf("ParseSMTPConfig must leave the password to the sealer, got %q", config.Password)
	}
	if config.FromEmail != "from@example.com" {
		t.Errorf("expected from email 'from@example.com', got '%s'", config.FromEmail)
	}
	if config.FromName != "From Name" {
		t.Errorf("expected from name 'From Name', got '%s'", config.FromName)
	}
	if config.UseTLS != false {
		t.Error("expected UseTLS to be false")
	}
}

func TestMergeSMTPConfig_InvalidExistingJSON(t *testing.T) {
	// Test MergeSMTPConfig with invalid existing JSON - should create new settings
	invalidJSON := []byte(`{invalid json}`)
	update := &UpdateSMTPConfigRequest{
		Host:      "new.mail.com",
		Port:      587,
		Username:  "newuser",
		FromEmail: "new@example.com",
		FromName:  "New Name",
		UseTLS:    true,
	}

	mergedJSON, err := MergeSMTPConfig(invalidJSON, update, nil)
	if err != nil {
		t.Fatalf("MergeSMTPConfig failed: %v", err)
	}

	// Parse and verify the new settings were created
	config, err := ParseSMTPConfig(mergedJSON)
	if err != nil {
		t.Fatalf("ParseSMTPConfig failed: %v", err)
	}

	if config.Host != "new.mail.com" {
		t.Errorf("expected host 'new.mail.com', got '%s'", config.Host)
	}
}

func TestSMTPPasswordSealedAtRest(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := testutil.CreateTestTenant(t, pool)
	ctx := context.Background()
	keys, err := credentials.LoadMasterKeys(func(name string) string {
		if name == credentials.EnvMasterKey {
			return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
		}
		return ""
	}, os.ReadFile)
	require.NoError(t, err)
	svc := NewServiceWithRepository(newEmailGORMRepository(t, pool), &MockMailSender{}).WithSealer(credentials.NewService(pool, keys))
	stored := func() string {
		var raw string
		require.NoError(t, pool.QueryRow(ctx, "SELECT settings::text FROM tenants WHERE id=$1", tenant.ID).Scan(&raw))
		return raw
	}

	// A legacy plaintext password is sealed the first time it is read.
	_, err = pool.Exec(ctx, `UPDATE tenants SET settings=COALESCE(settings,'{}'::jsonb)||'{"smtp_host":"mail.example.com","smtp_port":587,"smtp_from_email":"a@example.com","smtp_password":"legacy-secret"}' WHERE id=$1`, tenant.ID)
	require.NoError(t, err)
	config, err := svc.deliveryConfig(ctx, tenant.ID)
	require.NoError(t, err)
	require.Equal(t, "legacy-secret", config.Password)
	require.NotContains(t, stored(), "legacy-secret")
	require.NotContains(t, stored(), `"smtp_password"`)

	// A blank password keeps the sealed one; a new one replaces it.
	update := &UpdateSMTPConfigRequest{Host: "mail.example.com", Port: 587, FromEmail: "a@example.com"}
	require.NoError(t, svc.UpdateSMTPConfig(ctx, tenant.ID, update))
	config, err = svc.deliveryConfig(ctx, tenant.ID)
	require.NoError(t, err)
	require.Equal(t, "legacy-secret", config.Password)
	update.Password = "new-secret"
	require.NoError(t, svc.UpdateSMTPConfig(ctx, tenant.ID, update))
	require.NotContains(t, stored(), "new-secret")
	config, err = svc.deliveryConfig(ctx, tenant.ID)
	require.NoError(t, err)
	require.Equal(t, "new-secret", config.Password)

	// A settings writer working from an old read cannot bring the plaintext back or drop the sealed password.
	require.NoError(t, newEmailGORMRepository(t, pool).UpdateTenantSettings(ctx, tenant.ID, []byte(`{"smtp_host":"mail.example.com"}`)))
	_, err = pool.Exec(ctx, `UPDATE tenants SET settings=settings||'{"cash_flow_mapping":{}}' WHERE id=$1`, tenant.ID)
	require.NoError(t, err)
	config, err = svc.deliveryConfig(ctx, tenant.ID)
	require.NoError(t, err)
	require.Equal(t, "new-secret", config.Password)

	// The settings page still loads when the password cannot be decrypted.
	shown, err := NewServiceWithRepository(newEmailGORMRepository(t, pool), &MockMailSender{}).GetSMTPConfig(ctx, tenant.ID)
	require.NoError(t, err)
	require.Equal(t, "mail.example.com", shown.Host)
	require.Empty(t, shown.Password)

	// Another firm's data key cannot open it.
	other := testutil.CreateTestTenant(t, pool)
	var sealed string
	require.NoError(t, pool.QueryRow(ctx, "SELECT settings->>'smtp_password_sealed' FROM tenants WHERE id=$1", tenant.ID).Scan(&sealed))
	_, err = pool.Exec(ctx, `UPDATE tenants SET settings=COALESCE(settings,'{}'::jsonb)||jsonb_build_object('smtp_host','h','smtp_port',587,'smtp_from_email','a@example.com','smtp_password_sealed',$2::jsonb) WHERE id=$1`, other.ID, sealed)
	require.NoError(t, err)
	_, err = svc.deliveryConfig(ctx, other.ID)
	require.Error(t, err)
}

func TestGORMRepository_GetEmailLog_Limit(t *testing.T) {
	tenant, repo, ctx := setupEmailTest(t)

	// Create 10 email logs
	for i := 0; i < 10; i++ {
		log := &EmailLog{
			ID:             uuid.New().String(),
			TenantID:       tenant.ID,
			EmailType:      "INVOICE",
			RecipientEmail: "customer@example.com",
			Subject:        "Test " + string(rune('A'+i)),
			Status:         StatusPending,
		}
		if err := repo.CreateEmailLog(ctx, tenant.SchemaName, log); err != nil {
			t.Fatalf("CreateEmailLog failed: %v", err)
		}
		// Small delay to ensure different creation times for ordering
		time.Sleep(5 * time.Millisecond)
	}

	// Get only 5 logs
	logs, err := repo.GetEmailLog(ctx, tenant.SchemaName, tenant.ID, 5)
	if err != nil {
		t.Fatalf("GetEmailLog failed: %v", err)
	}

	if len(logs) != 5 {
		t.Errorf("expected 5 logs, got %d", len(logs))
	}

	// Verify they are ordered by created_at DESC (newest first)
	// Since we added a small delay between creations, the last created should be first
}

func TestGORMRepository_EmailLog_AllStatuses(t *testing.T) {
	tenant, repo, ctx := setupEmailTest(t)

	// Test all status types
	statuses := []EmailStatus{StatusPending, StatusSent, StatusFailed}

	for _, status := range statuses {
		logID := uuid.New().String()
		log := &EmailLog{
			ID:             logID,
			TenantID:       tenant.ID,
			EmailType:      "TEST",
			RecipientEmail: "test@example.com",
			Subject:        "Test " + string(status),
			Status:         status,
		}

		err := repo.CreateEmailLog(ctx, tenant.SchemaName, log)
		if err != nil {
			t.Fatalf("CreateEmailLog with status %s failed: %v", status, err)
		}
	}

	// Verify all logs were created
	logs, err := repo.GetEmailLog(ctx, tenant.SchemaName, tenant.ID, 10)
	if err != nil {
		t.Fatalf("GetEmailLog failed: %v", err)
	}

	if len(logs) != 3 {
		t.Errorf("expected 3 logs, got %d", len(logs))
	}
}

func TestGORMRepository_EmailLog_NullRecipientName(t *testing.T) {
	tenant, repo, ctx := setupEmailTest(t)

	// Create log without recipient name
	logID := uuid.New().String()
	log := &EmailLog{
		ID:             logID,
		TenantID:       tenant.ID,
		EmailType:      "TEST",
		RecipientEmail: "test@example.com",
		RecipientName:  "", // Empty recipient name
		Subject:        "Test",
		Status:         StatusPending,
	}

	err := repo.CreateEmailLog(ctx, tenant.SchemaName, log)
	if err != nil {
		t.Fatalf("CreateEmailLog failed: %v", err)
	}

	logs, err := repo.GetEmailLog(ctx, tenant.SchemaName, tenant.ID, 10)
	if err != nil {
		t.Fatalf("GetEmailLog failed: %v", err)
	}

	var found *EmailLog
	for i := range logs {
		if logs[i].ID == logID {
			found = &logs[i]
			break
		}
	}

	if found == nil {
		t.Fatal("log entry not found")
	}

	// RecipientName should be empty string via COALESCE
	if found.RecipientName != "" {
		t.Errorf("expected empty RecipientName, got '%s'", found.RecipientName)
	}
}

func TestNewGORMRepository(t *testing.T) {
	pool := testutil.SetupTestDB(t)

	repo := newEmailGORMRepository(t, pool)
	if repo == nil {
		t.Error("expected non-nil repository")
	}

	if repo.db == nil {
		t.Error("expected repository db to be set")
	}
}

func newEmailGORMRepository(t *testing.T, pool *pgxpool.Pool) *GORMRepository {
	t.Helper()

	gormDB, err := database.NewGormDBFromPool(context.Background(), pool)
	if err != nil {
		t.Fatalf("create gorm repository: %v", err)
	}
	return NewGORMRepository(gormDB)
}
