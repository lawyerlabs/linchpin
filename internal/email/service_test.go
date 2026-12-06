package email

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wneessen/go-mail"
)

// fakeSealer marks values instead of encrypting them.
type fakeSealer struct{}

func (fakeSealer) Seal(_ context.Context, _, _, plaintext string) ([]byte, []byte, error) {
	return []byte("sealed:" + plaintext), []byte("n"), nil
}

func (fakeSealer) Open(_ context.Context, _, _ string, ciphertext, _ []byte) (string, error) {
	return strings.TrimPrefix(string(ciphertext), "sealed:"), nil
}

// MockRepository implements Repository for testing
type MockRepository struct {
	// Function fields for mocking behavior
	GetTenantSettingsFn     func(ctx context.Context, tenantID string) ([]byte, error)
	UpdateTenantSettingsFn  func(ctx context.Context, tenantID string, settingsJSON []byte) error
	SetSealedSMTPPasswordFn func(ctx context.Context, tenantID string, ciphertext, nonce []byte) error
	CreateEmailLogFn        func(ctx context.Context, schemaName string, log *EmailLog) error
	UpdateEmailLogStatusFn  func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error
	GetEmailLogFn           func(ctx context.Context, schemaName, tenantID string, limit int) ([]EmailLog, error)

	// Track calls for assertions
	GetTenantSettingsCalled    bool
	UpdateTenantSettingsCalled bool
	CreateEmailLogCalled       bool
	UpdateEmailLogStatusCalled bool
	GetEmailLogCalled          bool
}

func (m *MockRepository) GetTenantSettings(ctx context.Context, tenantID string) ([]byte, error) {
	m.GetTenantSettingsCalled = true
	if m.GetTenantSettingsFn != nil {
		return m.GetTenantSettingsFn(ctx, tenantID)
	}
	return nil, nil
}

func (m *MockRepository) SetSealedSMTPPassword(ctx context.Context, tenantID string, ciphertext, nonce []byte) error {
	if m.SetSealedSMTPPasswordFn != nil {
		return m.SetSealedSMTPPasswordFn(ctx, tenantID, ciphertext, nonce)
	}
	return nil
}

func (m *MockRepository) UpdateTenantSettings(ctx context.Context, tenantID string, settingsJSON []byte) error {
	m.UpdateTenantSettingsCalled = true
	if m.UpdateTenantSettingsFn != nil {
		return m.UpdateTenantSettingsFn(ctx, tenantID, settingsJSON)
	}
	return nil
}

func (m *MockRepository) CreateEmailLog(ctx context.Context, schemaName string, log *EmailLog) error {
	m.CreateEmailLogCalled = true
	if m.CreateEmailLogFn != nil {
		return m.CreateEmailLogFn(ctx, schemaName, log)
	}
	return nil
}

func (m *MockRepository) UpdateEmailLogStatus(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
	m.UpdateEmailLogStatusCalled = true
	if m.UpdateEmailLogStatusFn != nil {
		return m.UpdateEmailLogStatusFn(ctx, schemaName, logID, status, sentAt, errorMessage)
	}
	return nil
}

func (m *MockRepository) GetEmailLog(ctx context.Context, schemaName, tenantID string, limit int) ([]EmailLog, error) {
	m.GetEmailLogCalled = true
	if m.GetEmailLogFn != nil {
		return m.GetEmailLogFn(ctx, schemaName, tenantID, limit)
	}
	return []EmailLog{}, nil
}

// MockMailSender implements MailSender for testing
type MockMailSender struct {
	SendMailFn     func(config *SMTPConfig, m *mail.Msg) error
	SendMailCalled bool
	LastConfig     *SMTPConfig
}

func (m *MockMailSender) SendMail(config *SMTPConfig, msg *mail.Msg) error {
	m.SendMailCalled = true
	m.LastConfig = config
	if m.SendMailFn != nil {
		return m.SendMailFn(config, msg)
	}
	return nil
}

// Helper to create valid SMTP settings JSON
func validSMTPSettingsJSON() []byte {
	settings := map[string]interface{}{
		"smtp_host":       "smtp.example.com",
		"smtp_port":       float64(587),
		"smtp_username":   "user@example.com",
		"smtp_password":   "password",
		"smtp_from_email": "noreply@example.com",
		"smtp_from_name":  "Test Company",
		"smtp_use_tls":    true,
	}
	data, _ := json.Marshal(settings)
	return data
}

// Helper to create empty settings JSON
func emptySMTPSettingsJSON() []byte {
	settings := map[string]interface{}{}
	data, _ := json.Marshal(settings)
	return data
}

func TestService_GetSMTPConfig_TenantOverridesEnvDefault(t *testing.T) {
	t.Setenv("PASSWORD_RESET_SMTP_HOST", "env-host.example.com")
	t.Setenv("PASSWORD_RESET_SMTP_FROM_EMAIL", "env-from@example.com")
	t.Setenv("PASSWORD_RESET_SMTP_USE_TLS", "true")

	t.Run("tenant settings override env defaults", func(t *testing.T) {
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
		}
		config, err := NewServiceWithRepository(repo, &MockMailSender{}).GetSMTPConfig(context.Background(), "tenant-1")
		if err != nil {
			t.Fatalf("GetSMTPConfig() error = %v", err)
		}
		if config.Host != "smtp.example.com" || config.FromEmail != "noreply@example.com" {
			t.Fatalf("tenant config = %+v, want tenant values", config)
		}
		if config.IsDefault {
			t.Error("IsDefault = true, want false for tenant config")
		}
	})

	t.Run("empty tenant settings use env defaults", func(t *testing.T) {
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return emptySMTPSettingsJSON(), nil
			},
		}
		config, err := NewServiceWithRepository(repo, &MockMailSender{}).GetSMTPConfig(context.Background(), "tenant-1")
		if err != nil {
			t.Fatalf("GetSMTPConfig() error = %v", err)
		}
		if config.Host != "env-host.example.com" || config.FromEmail != "env-from@example.com" {
			t.Fatalf("env config = %+v, want env defaults", config)
		}
		if !config.IsDefault {
			t.Error("IsDefault = false, want true for env defaults")
		}
	})
}

func TestService_UpdateSMTPConfig(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var capturedSettings []byte
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return emptySMTPSettingsJSON(), nil
			},
			UpdateTenantSettingsFn: func(ctx context.Context, tenantID string, settingsJSON []byte) error {
				capturedSettings = settingsJSON
				return nil
			},
		}
		svc := NewServiceWithRepository(repo, &MockMailSender{}).WithSealer(fakeSealer{})

		req := &UpdateSMTPConfigRequest{
			Host:      "new.smtp.com",
			Port:      465,
			Username:  "user",
			Password:  "pass",
			FromEmail: "new@example.com",
			FromName:  "New Sender",
			UseTLS:    true,
		}

		err := svc.UpdateSMTPConfig(context.Background(), "tenant-1", req)

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if !repo.UpdateTenantSettingsCalled {
			t.Error("expected UpdateTenantSettings to be called")
		}

		// Verify the settings were properly merged
		var savedSettings map[string]interface{}
		if err := json.Unmarshal(capturedSettings, &savedSettings); err != nil {
			t.Fatalf("failed to unmarshal saved settings: %v", err)
		}
		if savedSettings["smtp_host"] != "new.smtp.com" {
			t.Errorf("smtp_host = %v, want %v", savedSettings["smtp_host"], "new.smtp.com")
		}
		if strings.Contains(string(capturedSettings), "pass\"") || savedSettings["smtp_password_sealed"] == nil {
			t.Fatalf("password not sealed: %s", capturedSettings)
		}
		repo.GetTenantSettingsFn = func(context.Context, string) ([]byte, error) { return capturedSettings, nil }
		config, err := svc.deliveryConfig(context.Background(), "tenant-1")
		if err != nil || config.Password != "pass" {
			t.Fatalf("GetSMTPConfig() password = %q, %v; want the original", config.Password, err)
		}
	})

	t.Run("password refused without a master key", func(t *testing.T) {
		repo := &MockRepository{GetTenantSettingsFn: func(context.Context, string) ([]byte, error) { return emptySMTPSettingsJSON(), nil }}
		err := NewServiceWithRepository(repo, &MockMailSender{}).UpdateSMTPConfig(context.Background(), "tenant-1", &UpdateSMTPConfigRequest{Host: "h", Password: "p"})
		if !errors.Is(err, ErrPasswordStoreUnavailable) || repo.UpdateTenantSettingsCalled {
			t.Fatalf("err = %v, saved = %v; want refusal before saving", err, repo.UpdateTenantSettingsCalled)
		}
	})

	t.Run("legacy plaintext password is sealed on read", func(t *testing.T) {
		var sealedWith string
		repo := &MockRepository{
			GetTenantSettingsFn: func(context.Context, string) ([]byte, error) { return validSMTPSettingsJSON(), nil },
			SetSealedSMTPPasswordFn: func(_ context.Context, _ string, ciphertext, _ []byte) error {
				sealedWith = string(ciphertext)
				return nil
			},
		}
		config, err := NewServiceWithRepository(repo, &MockMailSender{}).WithSealer(fakeSealer{}).deliveryConfig(context.Background(), "tenant-1")
		if err != nil || config.Password != "password" || sealedWith != "sealed:password" {
			t.Fatalf("password = %q, sealed = %q, err = %v", config.Password, sealedWith, err)
		}
	})

	t.Run("get settings error", func(t *testing.T) {
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return nil, errors.New("db error")
			},
		}
		svc := NewServiceWithRepository(repo, &MockMailSender{})

		err := svc.UpdateSMTPConfig(context.Background(), "tenant-1", &UpdateSMTPConfigRequest{})

		if err == nil {
			t.Error("expected error, got nil")
		}
	})

	t.Run("update settings error", func(t *testing.T) {
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return emptySMTPSettingsJSON(), nil
			},
			UpdateTenantSettingsFn: func(ctx context.Context, tenantID string, settingsJSON []byte) error {
				return errors.New("db error")
			},
		}
		svc := NewServiceWithRepository(repo, &MockMailSender{})

		err := svc.UpdateSMTPConfig(context.Background(), "tenant-1", &UpdateSMTPConfigRequest{})

		if err == nil {
			t.Error("expected error, got nil")
		}
	})
}

func TestService_TestSMTP(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		mailer := &MockMailSender{}
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
		}
		svc := NewServiceWithRepository(repo, mailer)

		result, err := svc.TestSMTP(context.Background(), "tenant-1", "test@example.com")

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if !result.Success {
			t.Errorf("Success = false, want true, message: %s", result.Message)
		}
		if !mailer.SendMailCalled {
			t.Error("expected SendMail to be called")
		}
	})

	t.Run("smtp not configured", func(t *testing.T) {
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return emptySMTPSettingsJSON(), nil
			},
		}
		svc := NewServiceWithRepository(repo, &MockMailSender{})

		result, err := svc.TestSMTP(context.Background(), "tenant-1", "test@example.com")

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if result.Success {
			t.Error("Success = true, want false when SMTP not configured")
		}
		if result.Message != "SMTP is not configured" {
			t.Errorf("Message = %q, want %q", result.Message, "SMTP is not configured")
		}
	})

	t.Run("send mail error", func(t *testing.T) {
		mailer := &MockMailSender{
			SendMailFn: func(config *SMTPConfig, m *mail.Msg) error {
				return errors.New("connection refused")
			},
		}
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
		}
		svc := NewServiceWithRepository(repo, mailer)

		result, err := svc.TestSMTP(context.Background(), "tenant-1", "test@example.com")

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if result.Success {
			t.Error("Success = true, want false when send fails")
		}
	})
}

func TestService_SendEmail(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		mailer := &MockMailSender{}
		var logCreated bool
		var statusUpdated bool
		var updatedStatus EmailStatus
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
			CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
				logCreated = true
				return nil
			},
			UpdateEmailLogStatusFn: func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
				statusUpdated = true
				updatedStatus = status
				return nil
			},
		}
		svc := NewServiceWithRepository(repo, mailer)

		result, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", ToName: "John Doe", Subject: "Your invitation", Text: "Invitation body", HTML: "<p>Invitation body</p>"})

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if !result.Success {
			t.Error("Success = false, want true")
		}
		if result.LogID == "" {
			t.Error("LogID should not be empty")
		}
		if !logCreated {
			t.Error("expected email log to be created")
		}
		if !statusUpdated || updatedStatus != StatusSent {
			t.Errorf("status should be updated to SENT, got %v", updatedStatus)
		}
		if !mailer.SendMailCalled {
			t.Error("expected SendMail to be called")
		}
	})

	t.Run("smtp not configured", func(t *testing.T) {
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return emptySMTPSettingsJSON(), nil
			},
		}
		svc := NewServiceWithRepository(repo, &MockMailSender{})

		_, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", Subject: "Subject", HTML: "<p>Body</p>"})

		if err == nil {
			t.Error("expected error when SMTP not configured, got nil")
		}
	})

	t.Run("send mail error updates log as failed", func(t *testing.T) {
		var updatedStatus EmailStatus
		mailer := &MockMailSender{
			SendMailFn: func(config *SMTPConfig, m *mail.Msg) error {
				return errors.New("connection refused")
			},
		}
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
			CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
				return nil
			},
			UpdateEmailLogStatusFn: func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
				updatedStatus = status
				return nil
			},
		}
		svc := NewServiceWithRepository(repo, mailer)

		_, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", Subject: "Subject", HTML: "<p>Body</p>"})

		if err == nil {
			t.Error("expected error when send fails, got nil")
		}
		if updatedStatus != StatusFailed {
			t.Errorf("status should be updated to FAILED, got %v", updatedStatus)
		}
	})

	t.Run("send mail error with log update failure", func(t *testing.T) {
		mailer := &MockMailSender{
			SendMailFn: func(config *SMTPConfig, m *mail.Msg) error {
				return errors.New("connection refused")
			},
		}
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
			CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
				return nil
			},
			UpdateEmailLogStatusFn: func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
				return errors.New("log update failed")
			},
		}
		svc := NewServiceWithRepository(repo, mailer)

		_, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", Subject: "Subject", HTML: "<p>Body</p>"})

		// Should still return send error even if log update fails
		if err == nil {
			t.Error("expected error when send fails, got nil")
		}
		if !strings.Contains(err.Error(), "failed to send email") {
			t.Errorf("error should contain 'failed to send email', got %q", err.Error())
		}
	})

	t.Run("create email log error", func(t *testing.T) {
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
			CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
				return errors.New("db error")
			},
		}
		svc := NewServiceWithRepository(repo, &MockMailSender{})

		_, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", Subject: "Subject", HTML: "<p>Body</p>"})

		if err == nil {
			t.Error("expected error when create log fails, got nil")
		}
	})

	t.Run("success update log error after send", func(t *testing.T) {
		mailer := &MockMailSender{}
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
			CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
				return nil
			},
			UpdateEmailLogStatusFn: func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
				// Return error when updating to SENT status
				if status == StatusSent {
					return errors.New("update log error")
				}
				return nil
			},
		}
		svc := NewServiceWithRepository(repo, mailer)

		// Should still succeed even if log update fails
		result, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", Subject: "Subject", HTML: "<p>Body</p>"})

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if !result.Success {
			t.Error("Success = false, want true")
		}
	})
}

func TestService_GetEmailLog(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		expectedLogs := []EmailLog{
			{
				ID:             "log-1",
				TenantID:       "tenant-1",
				EmailType:      "invitation",
				RecipientEmail: "customer@example.com",
				Subject:        "Invoice",
				Status:         StatusSent,
			},
		}
		repo := &MockRepository{
			GetEmailLogFn: func(ctx context.Context, schemaName, tenantID string, limit int) ([]EmailLog, error) {
				return expectedLogs, nil
			},
		}
		svc := NewServiceWithRepository(repo, &MockMailSender{})

		logs, err := svc.GetEmailLog(context.Background(), "tenant_test", "tenant-1", 50)

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if len(logs) != 1 {
			t.Errorf("len(logs) = %d, want 1", len(logs))
		}
		if logs[0].ID != "log-1" {
			t.Errorf("ID = %q, want %q", logs[0].ID, "log-1")
		}
	})

	t.Run("repository error", func(t *testing.T) {
		repo := &MockRepository{
			GetEmailLogFn: func(ctx context.Context, schemaName, tenantID string, limit int) ([]EmailLog, error) {
				return nil, errors.New("db error")
			},
		}
		svc := NewServiceWithRepository(repo, &MockMailSender{})

		_, err := svc.GetEmailLog(context.Background(), "tenant_test", "tenant-1", 50)

		if err == nil {
			t.Error("expected error, got nil")
		}
	})
}

func TestParseSMTPConfig(t *testing.T) {
	t.Run("valid config", func(t *testing.T) {
		config, err := ParseSMTPConfig(validSMTPSettingsJSON())

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if config.Host != "smtp.example.com" {
			t.Errorf("Host = %q, want %q", config.Host, "smtp.example.com")
		}
		if config.Port != 587 {
			t.Errorf("Port = %d, want %d", config.Port, 587)
		}
	})

	t.Run("empty config uses defaults", func(t *testing.T) {
		config, err := ParseSMTPConfig(emptySMTPSettingsJSON())

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if config.Port != 587 {
			t.Errorf("Port = %d, want default 587", config.Port)
		}
		if !config.UseTLS {
			t.Error("UseTLS should default to true")
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		_, err := ParseSMTPConfig([]byte("not json"))

		if err == nil {
			t.Error("expected error for invalid JSON, got nil")
		}
	})
}

func TestMergeSMTPConfig(t *testing.T) {
	t.Run("merge into empty settings", func(t *testing.T) {
		req := &UpdateSMTPConfigRequest{
			Host:      "smtp.new.com",
			Port:      587,
			FromEmail: "from@new.com",
		}

		result, err := MergeSMTPConfig(emptySMTPSettingsJSON(), req, nil)

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		var settings map[string]interface{}
		if err := json.Unmarshal(result, &settings); err != nil {
			t.Fatalf("failed to unmarshal result: %v", err)
		}
		if settings["smtp_host"] != "smtp.new.com" {
			t.Errorf("smtp_host = %v, want %v", settings["smtp_host"], "smtp.new.com")
		}
	})

	t.Run("preserves password if not provided", func(t *testing.T) {
		existingSettings := map[string]interface{}{
			"smtp_host":     "old.smtp.com",
			"smtp_password": "secret",
		}
		existingJSON, _ := json.Marshal(existingSettings)

		req := &UpdateSMTPConfigRequest{
			Host:     "new.smtp.com",
			Password: "", // Not provided
		}

		result, err := MergeSMTPConfig(existingJSON, req, nil)

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		var settings map[string]interface{}
		if err := json.Unmarshal(result, &settings); err != nil {
			t.Fatalf("failed to unmarshal result: %v", err)
		}
		if settings["smtp_password"] != "secret" {
			t.Errorf("smtp_password should be preserved, got %v", settings["smtp_password"])
		}
	})

	t.Run("replaces a plaintext password with the sealed one", func(t *testing.T) {
		existingSettings := map[string]interface{}{
			"smtp_host":     "old.smtp.com",
			"smtp_password": "old_secret",
		}
		existingJSON, _ := json.Marshal(existingSettings)

		req := &UpdateSMTPConfigRequest{
			Host:     "new.smtp.com",
			Password: "new_secret",
		}

		result, err := MergeSMTPConfig(existingJSON, req, &SealedPassword{Ciphertext: []byte("c"), Nonce: []byte("n")})

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		var settings map[string]interface{}
		if err := json.Unmarshal(result, &settings); err != nil {
			t.Fatalf("failed to unmarshal result: %v", err)
		}
		if _, ok := settings["smtp_password"]; ok || settings["smtp_password_sealed"] == nil {
			t.Errorf("settings = %v, want only the sealed password", settings)
		}
	})

	t.Run("handles invalid existing JSON", func(t *testing.T) {
		req := &UpdateSMTPConfigRequest{
			Host: "smtp.new.com",
		}

		result, err := MergeSMTPConfig([]byte("not json"), req, nil)

		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		var settings map[string]interface{}
		if err := json.Unmarshal(result, &settings); err != nil {
			t.Fatalf("failed to unmarshal result: %v", err)
		}
		if settings["smtp_host"] != "smtp.new.com" {
			t.Errorf("smtp_host = %v, want %v", settings["smtp_host"], "smtp.new.com")
		}
	})
}

func TestDefaultMailSender(t *testing.T) {
	t.Run("SendMail returns error for invalid host", func(t *testing.T) {
		sender := &DefaultMailSender{}
		config := &SMTPConfig{
			Host:      "invalid.host.that.does.not.exist.example.com",
			Port:      587,
			FromEmail: "test@example.com",
			UseTLS:    false,
		}

		m := mail.NewMsg()
		_ = m.From("test@example.com")
		_ = m.To("recipient@example.com")
		m.Subject("Test")
		m.SetBodyString(mail.TypeTextPlain, "Test body")

		err := sender.SendMail(config, m)

		// Should return an error because the host doesn't exist
		if err == nil {
			t.Error("expected error for invalid host, got nil")
		}
	})
}

func TestNewServiceWithRepository(t *testing.T) {
	repo := &MockRepository{}
	mailer := &MockMailSender{}

	svc := NewServiceWithRepository(repo, mailer)

	if svc == nil {
		t.Error("NewServiceWithRepository returned nil")
	}
	if svc.repo != repo {
		t.Error("repo not set correctly")
	}
	if svc.mailer != mailer {
		t.Error("mailer not set correctly")
	}
}

func TestNewServiceNilPoolConfiguresDefaultMailer(t *testing.T) {
	svc := NewService(nil)

	if svc == nil {
		t.Fatal("NewService(nil) returned nil")
	}
	if svc.repo != nil {
		t.Fatalf("NewService(nil).repo = %#v, want nil", svc.repo)
	}
	if _, ok := svc.mailer.(*DefaultMailSender); !ok {
		t.Fatalf("NewService(nil).mailer = %T, want *DefaultMailSender", svc.mailer)
	}
}

func TestServiceRepositoryGuardErrors(t *testing.T) {
	svc := NewService(nil)
	ctx := context.Background()
	want := "email service repository is not configured"

	if _, err := svc.GetSMTPConfig(ctx, "tenant-1"); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("GetSMTPConfig error = %v, want containing %q", err, want)
	}
	if err := svc.UpdateSMTPConfig(ctx, "tenant-1", &UpdateSMTPConfigRequest{}); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("UpdateSMTPConfig error = %v, want containing %q", err, want)
	}
	if _, err := svc.SendEmail(ctx, "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", Subject: "Subject", HTML: "<p>Body</p>"}); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("SendEmail error = %v, want containing %q", err, want)
	}
	if _, err := svc.GetEmailLog(ctx, "tenant_test", "tenant-1", 10); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("GetEmailLog error = %v, want containing %q", err, want)
	}

	result, err := svc.TestSMTP(ctx, "tenant-1", "test@example.com")
	if err != nil {
		t.Fatalf("TestSMTP returned unexpected error: %v", err)
	}
	if result.Success || !strings.Contains(result.Message, want) {
		t.Fatalf("TestSMTP result = %+v, want failure containing %q", result, want)
	}
}

func TestServiceMailerGuardErrors(t *testing.T) {
	ctx := context.Background()
	want := "email service mailer is not configured"

	t.Run("TestSMTP", func(t *testing.T) {
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
		}
		svc := NewServiceWithRepository(repo, nil)

		result, err := svc.TestSMTP(ctx, "tenant-1", "test@example.com")
		if err != nil {
			t.Fatalf("TestSMTP returned unexpected error: %v", err)
		}
		if result.Success || !strings.Contains(result.Message, want) {
			t.Fatalf("TestSMTP result = %+v, want failure containing %q", result, want)
		}
	})

	t.Run("SendEmail", func(t *testing.T) {
		var updatedStatus EmailStatus
		var updateErrorMessage string
		repo := &MockRepository{
			GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
				return validSMTPSettingsJSON(), nil
			},
			CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
				return nil
			},
			UpdateEmailLogStatusFn: func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
				updatedStatus = status
				updateErrorMessage = errorMessage
				return nil
			},
		}
		svc := NewServiceWithRepository(repo, nil)

		_, err := svc.SendEmail(ctx, "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", Subject: "Subject", HTML: "<p>Body</p>"})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("SendEmail error = %v, want containing %q", err, want)
		}
		if updatedStatus != StatusFailed {
			t.Fatalf("updatedStatus = %s, want %s", updatedStatus, StatusFailed)
		}
		if !strings.Contains(updateErrorMessage, want) {
			t.Fatalf("UpdateEmailLogStatus errorMessage = %q, want containing %q", updateErrorMessage, want)
		}
	})
}

func TestService_SendEmail_GetSettingsError(t *testing.T) {
	repo := &MockRepository{
		GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
			return nil, errors.New("db error")
		},
	}
	svc := NewServiceWithRepository(repo, &MockMailSender{})

	_, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", Subject: "Subject", HTML: "<p>Body</p>"})

	if err == nil {
		t.Error("expected error when get settings fails")
	}
}

func TestService_TestSMTP_GetConfigError(t *testing.T) {
	repo := &MockRepository{
		GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
			return nil, errors.New("db error")
		},
	}
	svc := NewServiceWithRepository(repo, &MockMailSender{})

	result, err := svc.TestSMTP(context.Background(), "tenant-1", "test@example.com")

	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if result.Success {
		t.Error("Success = true, want false when get config fails")
	}
	if result.Message == "" {
		t.Error("Message should contain error info")
	}
}

func TestService_TestSMTP_InvalidFromAddress(t *testing.T) {
	settingsJSON := func() []byte {
		settings := map[string]interface{}{
			"smtp_host":       "smtp.example.com",
			"smtp_port":       float64(587),
			"smtp_from_email": "invalid-email", // Invalid from email
		}
		data, _ := json.Marshal(settings)
		return data
	}()

	repo := &MockRepository{
		GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
			return settingsJSON, nil
		},
	}
	svc := NewServiceWithRepository(repo, &MockMailSender{})

	result, err := svc.TestSMTP(context.Background(), "tenant-1", "valid@example.com")

	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if result.Success {
		t.Error("Success = true, want false for invalid from address")
	}
	if !strings.Contains(result.Message, "invalid from address") {
		t.Errorf("Message = %q, should contain 'invalid from address'", result.Message)
	}
}

func TestService_TestSMTP_InvalidRecipientAddress(t *testing.T) {
	repo := &MockRepository{
		GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
			return validSMTPSettingsJSON(), nil
		},
	}
	svc := NewServiceWithRepository(repo, &MockMailSender{})

	result, err := svc.TestSMTP(context.Background(), "tenant-1", "invalid-recipient")

	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if result.Success {
		t.Error("Success = true, want false for invalid recipient address")
	}
	if !strings.Contains(result.Message, "invalid recipient address") {
		t.Errorf("Message = %q, should contain 'invalid recipient address'", result.Message)
	}
}

func TestService_SendEmail_InvalidFromEmail(t *testing.T) {
	settingsJSON := func() []byte {
		settings := map[string]interface{}{
			"smtp_host":       "smtp.example.com",
			"smtp_port":       float64(587),
			"smtp_from_email": "invalid-email", // Invalid
			"smtp_from_name":  "Test Company",
		}
		data, _ := json.Marshal(settings)
		return data
	}()

	repo := &MockRepository{
		GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
			return settingsJSON, nil
		},
		CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
			return nil
		},
		UpdateEmailLogStatusFn: func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
			return nil
		},
	}
	svc := NewServiceWithRepository(repo, &MockMailSender{})

	_, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", ToName: "John Doe", Subject: "Subject", HTML: "<p>Body</p>"})

	if err == nil {
		t.Error("expected error for invalid from email")
	}
}

func TestService_SendEmail_InvalidFromEmailNoName(t *testing.T) {
	settingsJSON := func() []byte {
		settings := map[string]interface{}{
			"smtp_host":       "smtp.example.com",
			"smtp_port":       float64(587),
			"smtp_from_email": "invalid-email", // Invalid
			"smtp_from_name":  "",              // No from name
		}
		data, _ := json.Marshal(settings)
		return data
	}()

	repo := &MockRepository{
		GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
			return settingsJSON, nil
		},
		CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
			return nil
		},
		UpdateEmailLogStatusFn: func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
			return nil
		},
	}
	svc := NewServiceWithRepository(repo, &MockMailSender{})

	_, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "customer@example.com", Subject: "Subject", HTML: "<p>Body</p>"})

	if err == nil {
		t.Error("expected error for invalid from email")
	}
}

func TestService_SendEmail_InvalidRecipientEmail(t *testing.T) {
	repo := &MockRepository{
		GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
			return validSMTPSettingsJSON(), nil
		},
		CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
			return nil
		},
		UpdateEmailLogStatusFn: func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
			return nil
		},
	}
	svc := NewServiceWithRepository(repo, &MockMailSender{})

	_, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "invalid-recipient", ToName: "John Doe", Subject: "Subject", HTML: "<p>Body</p>"})

	if err == nil {
		t.Error("expected error for invalid recipient email")
	}
}

func TestService_SendEmail_InvalidRecipientEmailNoName(t *testing.T) {
	repo := &MockRepository{
		GetTenantSettingsFn: func(ctx context.Context, tenantID string) ([]byte, error) {
			return validSMTPSettingsJSON(), nil
		},
		CreateEmailLogFn: func(ctx context.Context, schemaName string, log *EmailLog) error {
			return nil
		},
		UpdateEmailLogStatusFn: func(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
			return nil
		},
	}
	svc := NewServiceWithRepository(repo, &MockMailSender{})

	_, err := svc.SendEmail(context.Background(), "tenant_test", "tenant-1", "invitation", Message{To: "invalid-recipient", Subject: "Subject", HTML: "<p>Body</p>"})

	if err == nil {
		t.Error("expected error for invalid recipient email")
	}
}

func TestDefaultMailSender_WithAuthAndTLS(t *testing.T) {
	sender := &DefaultMailSender{}
	config := &SMTPConfig{
		Host:      "invalid.host.example.com",
		Port:      587,
		Username:  "testuser",
		Password:  "testpass",
		FromEmail: "test@example.com",
		UseTLS:    true,
	}

	m := mail.NewMsg()
	_ = m.From("test@example.com")
	_ = m.To("recipient@example.com")
	m.Subject("Test")
	m.SetBodyString(mail.TypeTextPlain, "Test body")

	err := sender.SendMail(config, m)

	// Should return an error because the host doesn't exist
	if err == nil {
		t.Error("expected error for invalid host with TLS, got nil")
	}
}
