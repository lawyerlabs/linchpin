package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wneessen/go-mail"

	"github.com/lawyerlabs/linchpin/internal/email"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func setupEmailHandlers() (*Handlers, *emailHandlerRepository, *emailHandlerMailer) {
	repo := &emailHandlerRepository{
		settings: make(map[string][]byte),
		logs:     []email.EmailLog{},
	}
	repo.settings["tenant-1"] = []byte(`{
		"smtp_host":"smtp.example.com",
		"smtp_port":587,
		"smtp_username":"user@example.com",
		"smtp_password":"secret",
		"smtp_from_email":"billing@example.com",
		"smtp_from_name":"Billing",
		"smtp_use_tls":true
	}`)
	repo.logs = append(repo.logs, email.EmailLog{
		ID:             "log-1",
		TenantID:       "tenant-1",
		EmailType:      "invitation",
		RecipientEmail: "customer@example.com",
		Subject:        "Invitation",
		Status:         email.StatusSent,
		CreatedAt:      time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	mailer := &emailHandlerMailer{}
	tenantRepo := newMockTenantRepository()
	tenantRepo.tenants["tenant-1"] = &tenant.Tenant{ID: "tenant-1", SchemaName: "tenant_test"}

	h := &Handlers{
		tenantService: tenant.NewServiceWithRepository(tenantRepo),
		emailService:  email.NewServiceWithRepository(repo, mailer).WithSealer(testSealer{}),
	}
	return h, repo, mailer
}

func TestGetSMTPConfigHidesServerDefaults(t *testing.T) {
	t.Setenv("PASSWORD_RESET_SMTP_HOST", "smtp.server.example")
	t.Setenv("PASSWORD_RESET_SMTP_FROM_EMAIL", "server@example.com")

	repo := &emailHandlerRepository{
		settings: map[string][]byte{"tenant-1": []byte(`{}`)},
		logs:     []email.EmailLog{},
	}
	h := &Handlers{emailService: email.NewServiceWithRepository(repo, &emailHandlerMailer{})}
	req := withURLParams(httptest.NewRequest(http.MethodGet, "/tenants/tenant-1/settings/smtp", nil), map[string]string{"tenantID": "tenant-1"})
	w := httptest.NewRecorder()

	h.GetSMTPConfig(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var config email.SMTPConfig
	require.NoError(t, json.NewDecoder(w.Body).Decode(&config))
	assert.True(t, config.IsDefault)
	assert.Empty(t, config.Host)
	assert.Empty(t, config.FromEmail)
	assert.Zero(t, config.Port)
}

type emailHandlerRepository struct {
	settings map[string][]byte
	logs     []email.EmailLog
}

func (r *emailHandlerRepository) GetTenantSettings(_ context.Context, tenantID string) ([]byte, error) {
	if settings, ok := r.settings[tenantID]; ok {
		return append([]byte(nil), settings...), nil
	}
	return []byte(`{}`), nil
}

func (r *emailHandlerRepository) SetSealedSMTPPassword(context.Context, string, []byte, []byte) error {
	return nil
}

// UpdateTenantSettings merges the patch like the GORM repository does.
func (r *emailHandlerRepository) UpdateTenantSettings(_ context.Context, tenantID string, settingsJSON []byte) error {
	current := map[string]json.RawMessage{}
	_ = json.Unmarshal(r.settings[tenantID], &current)
	var patch map[string]json.RawMessage
	if err := json.Unmarshal(settingsJSON, &patch); err != nil {
		return err
	}
	if _, ok := patch["smtp_password_sealed"]; ok {
		delete(current, "smtp_password")
	}
	for k, v := range patch {
		current[k] = v
	}
	merged, err := json.Marshal(current)
	r.settings[tenantID] = merged
	return err
}

func (r *emailHandlerRepository) CreateEmailLog(_ context.Context, _ string, log *email.EmailLog) error {
	r.logs = append([]email.EmailLog{*log}, r.logs...)
	return nil
}

func (r *emailHandlerRepository) UpdateEmailLogStatus(_ context.Context, _, logID string, status email.EmailStatus, sentAt *time.Time, errorMessage string) error {
	for i := range r.logs {
		if r.logs[i].ID == logID {
			r.logs[i].Status = status
			r.logs[i].SentAt = sentAt
			r.logs[i].ErrorMessage = errorMessage
			return nil
		}
	}
	return nil
}

func (r *emailHandlerRepository) GetEmailLog(_ context.Context, _, tenantID string, limit int) ([]email.EmailLog, error) {
	logs := make([]email.EmailLog, 0, len(r.logs))
	for _, log := range r.logs {
		if log.TenantID == tenantID {
			logs = append(logs, log)
		}
	}
	if limit > 0 && len(logs) > limit {
		logs = logs[:limit]
	}
	return logs, nil
}

type emailHandlerMailer struct {
	sentCount int
}

func (m *emailHandlerMailer) SendMail(_ *email.SMTPConfig, _ *mail.Msg) error {
	m.sentCount++
	return nil
}

// testSealer reverses values so tests can see a password never lands in settings as typed.
type testSealer struct{}

func (testSealer) Seal(_ context.Context, _, _, plaintext string) ([]byte, []byte, error) {
	r := []rune(plaintext)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return []byte(string(r)), []byte("n"), nil
}

func (s testSealer) Open(ctx context.Context, tenantID, purpose string, ciphertext, _ []byte) (string, error) {
	plain, _, err := s.Seal(ctx, tenantID, purpose, string(ciphertext))
	return string(plain), err
}

func TestUpdateSMTPConfigWithoutMasterKey(t *testing.T) {
	h, _, _ := setupEmailHandlers()
	h.emailService = email.NewServiceWithRepository(&emailHandlerRepository{settings: map[string][]byte{}}, &emailHandlerMailer{})
	claims := createTestClaims("user-1", "user@example.com", "tenant-1", "admin")
	req := withURLParams(makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/settings/smtp", email.UpdateSMTPConfigRequest{Host: "smtp.example.com", Port: 587, Password: "p", FromEmail: "a@example.com"}, claims), map[string]string{"tenantID": "tenant-1"})
	w := httptest.NewRecorder()
	h.UpdateSMTPConfig(w, req)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}
