package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wneessen/go-mail"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/email"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

type failingInvitationMailer struct{}

func (failingInvitationMailer) SendMail(_ *email.SMTPConfig, _ *mail.Msg) error {
	return errors.New("smtp down")
}

type capturingInvitationMailer struct {
	msgs []*mail.Msg
}

func (m *capturingInvitationMailer) SendMail(_ *email.SMTPConfig, msg *mail.Msg) error {
	m.msgs = append(m.msgs, msg)
	return nil
}

func createInvitationForTest(t *testing.T, h *Handlers) map[string]any {
	t.Helper()
	claims := &auth.Claims{UserID: "user-1", TenantID: "tenant-1", Role: tenant.RoleOwner}
	req := makeAuthenticatedRequest(http.MethodPost, "/tenants/tenant-1/invitations", map[string]string{
		"email": "newuser@example.com",
		"role":  tenant.RoleViewer,
	}, claims)
	req = withURLParams(req, map[string]string{"tenantID": "tenant-1"})
	w := httptest.NewRecorder()
	h.CreateInvitation(w, req)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var resp map[string]any
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	return resp
}

func newInvitationEmailHandlers(t *testing.T, mailer email.MailSender) (*Handlers, *emailHandlerRepository) {
	t.Helper()
	h, tenantRepo := setupTenantTestHandlers()
	tenantRepo.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
	repo := &emailHandlerRepository{
		settings: map[string][]byte{"tenant-1": []byte(`{"smtp_host":"smtp.example.com","smtp_port":587,"smtp_from_email":"billing@example.com","smtp_use_tls":true}`)},
		logs:     []email.EmailLog{},
	}
	h.emailService = email.NewServiceWithRepository(repo, mailer)
	h.passwordResetBaseURL = "https://app.example.com/account/recover?source=email"
	return h, repo
}

func TestCreateInvitationEmailsLink(t *testing.T) {
	mailer := &capturingInvitationMailer{}
	h, _ := newInvitationEmailHandlers(t, mailer)

	resp := createInvitationForTest(t, h)

	assert.Equal(t, true, resp["email_sent"])
	_, hasURL := resp["invite_url"]
	assert.False(t, hasURL, "invite_url must only be returned when email was not sent")
	assert.NotContains(t, resp, "token")
	require.Len(t, mailer.msgs, 1)
	var body strings.Builder
	_, err := mailer.msgs[0].WriteTo(&body)
	require.NoError(t, err)
	assert.Contains(t, body.String(), "https://app.example.com/invite?token=")
}

func TestCreateInvitationReturnsLinkWhenSMTPNotConfigured(t *testing.T) {
	h, repo := newInvitationEmailHandlers(t, &capturingInvitationMailer{})
	repo.settings["tenant-1"] = []byte(`{}`)

	resp := createInvitationForTest(t, h)

	assert.Equal(t, false, resp["email_sent"])
	inviteURL, _ := resp["invite_url"].(string)
	assert.True(t, strings.HasPrefix(inviteURL, "https://app.example.com/invite?token="), inviteURL)
	assert.NotContains(t, resp, "token")
}

func TestCreateInvitationSurvivesMailerError(t *testing.T) {
	h, _ := newInvitationEmailHandlers(t, failingInvitationMailer{})

	resp := createInvitationForTest(t, h)

	assert.Equal(t, false, resp["email_sent"])
	inviteURL, _ := resp["invite_url"].(string)
	assert.Contains(t, inviteURL, "/invite?token=")
}

func TestInvitationJSONOmitsToken(t *testing.T) {
	// List and get-by-token return UserInvitation directly, so its JSON must never carry the token.
	raw, err := json.Marshal(tenant.UserInvitation{ID: "inv-1", Email: "a@example.com", Token: "secret-token"})
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "secret-token")
	assert.NotContains(t, string(raw), "token")
}
