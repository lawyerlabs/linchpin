package email

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"
	"github.com/wneessen/go-mail"

	"github.com/lawyerlabs/linchpin/internal/database"
)

// LoadPasswordResetSMTPConfig loads SMTP config from PASSWORD_RESET_SMTP_*
// environment variables. Returns nil when required vars (host, from email)
// are unset.
func LoadPasswordResetSMTPConfig() *SMTPConfig {
	host := strings.TrimSpace(os.Getenv("PASSWORD_RESET_SMTP_HOST"))
	fromEmail := strings.TrimSpace(os.Getenv("PASSWORD_RESET_SMTP_FROM_EMAIL"))
	if host == "" || fromEmail == "" {
		return nil
	}

	port := 587
	if rawPort := strings.TrimSpace(os.Getenv("PASSWORD_RESET_SMTP_PORT")); rawPort != "" {
		parsedPort, err := strconv.Atoi(rawPort)
		if err != nil || parsedPort <= 0 || parsedPort > 65535 {
			log.Logger.Warn().Str("port", rawPort).Msg("Invalid PASSWORD_RESET_SMTP_PORT, using 587")
		} else {
			port = parsedPort
		}
	}

	return &SMTPConfig{
		Host:      host,
		Port:      port,
		Username:  strings.TrimSpace(os.Getenv("PASSWORD_RESET_SMTP_USERNAME")),
		Password:  os.Getenv("PASSWORD_RESET_SMTP_PASSWORD"),
		FromEmail: fromEmail,
		FromName:  strings.TrimSpace(os.Getenv("PASSWORD_RESET_SMTP_FROM_NAME")),
		UseTLS:    strings.EqualFold(strings.TrimSpace(os.Getenv("PASSWORD_RESET_SMTP_USE_TLS")), "true"),
	}
}

// MailSender is an interface for sending mail (for testing)
type MailSender interface {
	SendMail(config *SMTPConfig, m *mail.Msg) error
}

// DefaultMailSender implements MailSender using go-mail
type DefaultMailSender struct{}

// SendMail sends an email using go-mail
func (d *DefaultMailSender) SendMail(config *SMTPConfig, m *mail.Msg) error {
	var opts []mail.Option
	opts = append(opts, mail.WithPort(config.Port))

	if config.Username != "" {
		opts = append(opts, mail.WithSMTPAuth(mail.SMTPAuthPlain))
		opts = append(opts, mail.WithUsername(config.Username))
		opts = append(opts, mail.WithPassword(config.Password))
	}

	opts = append(opts, smtpTLSOptions(config)...)

	client, err := mail.NewClient(config.Host, opts...)
	if err != nil {
		return fmt.Errorf("failed to create mail client: %w", err)
	}

	if err := dialAndSendMail(client, m); err != nil {
		return fmt.Errorf("failed to send email: %w", err)
	}

	return nil
}

// smtpImplicitTLSPort is the submission port where TLS starts at connect (RFC 8314), as Cloudflare Email Sending requires.
const smtpImplicitTLSPort = 465

// smtpTLSOptions picks the transport: port 465 is always implicit TLS; otherwise UseTLS requires STARTTLS.
func smtpTLSOptions(config *SMTPConfig) []mail.Option {
	tlsConfig := mail.WithTLSConfig(&tls.Config{ServerName: config.Host, MinVersion: tls.VersionTLS12})
	if config.Port == smtpImplicitTLSPort {
		return []mail.Option{mail.WithSSL(), tlsConfig}
	}
	if config.UseTLS {
		return []mail.Option{mail.WithTLSPortPolicy(mail.TLSMandatory), tlsConfig}
	}
	return nil
}

// Service handles email operations
type Service struct {
	repo          Repository
	mailer        MailSender
	defaultConfig *SMTPConfig
	sealer        Sealer
}

// Sealer encrypts the SMTP password per tenant; credentials.Service implements it.
type Sealer interface {
	Seal(ctx context.Context, tenantID, purpose, plaintext string) (ciphertext, nonce []byte, err error)
	Open(ctx context.Context, tenantID, purpose string, ciphertext, nonce []byte) (string, error)
}

// ErrPasswordStoreUnavailable means a tenant SMTP password cannot be stored or read because no master key is configured.
var ErrPasswordStoreUnavailable = errors.New("SMTP passwords are stored encrypted; the operator must set CREDENTIALS_MASTER_KEY")

const smtpPasswordPurpose = "smtp_password"

// WithSealer stores tenant SMTP passwords encrypted. Without a sealer they cannot be saved or read.
func (s *Service) WithSealer(sealer Sealer) *Service {
	s.sealer = sealer
	return s
}

// SealedPassword is the stored form of a tenant SMTP password.
type SealedPassword struct {
	Ciphertext []byte `json:"ciphertext"`
	Nonce      []byte `json:"nonce"`
}

func (s *Service) sealPassword(ctx context.Context, tenantID, password string) (*SealedPassword, error) {
	if s.sealer == nil {
		return nil, ErrPasswordStoreUnavailable
	}
	ciphertext, nonce, err := s.sealer.Seal(ctx, tenantID, smtpPasswordPurpose, password)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPasswordStoreUnavailable, err)
	}
	return &SealedPassword{Ciphertext: ciphertext, Nonce: nonce}, nil
}

// openPassword decrypts the stored password, sealing a legacy plaintext one in place first.
func (s *Service) openPassword(ctx context.Context, repo Repository, tenantID string, settingsJSON []byte) (string, error) {
	var stored struct {
		Sealed *SealedPassword `json:"smtp_password_sealed"`
		Plain  string          `json:"smtp_password"`
	}
	if err := json.Unmarshal(settingsJSON, &stored); err != nil {
		return "", fmt.Errorf("failed to parse settings: %w", err)
	}
	if stored.Sealed != nil {
		if s.sealer == nil {
			return "", ErrPasswordStoreUnavailable
		}
		return s.sealer.Open(ctx, tenantID, smtpPasswordPurpose, stored.Sealed.Ciphertext, stored.Sealed.Nonce)
	}
	if stored.Plain == "" {
		return "", nil
	}
	if s.sealer == nil {
		// shortcut: a legacy plaintext password still sends until a master key is set; it is sealed on first use after that.
		return stored.Plain, nil
	}
	sealed, err := s.sealPassword(ctx, tenantID, stored.Plain)
	if err != nil {
		return "", err
	}
	if err := repo.SetSealedSMTPPassword(ctx, tenantID, sealed.Ciphertext, sealed.Nonce); err != nil {
		return "", err
	}
	return stored.Plain, nil
}

var (
	newGormDBFromPool = database.NewGormDBFromPool
	mergeSMTPConfig   = MergeSMTPConfig
	dialAndSendMail   = func(client *mail.Client, m *mail.Msg) error {
		return client.DialAndSend(m)
	}
	errEmailRepositoryNotConfigured = errors.New("email service repository is not configured")
	errEmailMailerNotConfigured     = errors.New("email service mailer is not configured")
)

// NewService creates a new email service
func NewService(db *pgxpool.Pool) *Service {
	if db == nil {
		return &Service{mailer: &DefaultMailSender{}, defaultConfig: LoadPasswordResetSMTPConfig()}
	}
	gormDB, err := newGormDBFromPool(context.Background(), db)
	if err != nil {
		panic(fmt.Errorf("create email GORM repository: %w", err))
	}
	return &Service{
		repo:          NewGORMRepository(gormDB),
		mailer:        &DefaultMailSender{},
		defaultConfig: LoadPasswordResetSMTPConfig(),
	}
}

// NewServiceWithRepository creates a new email service with a custom repository (for testing)
func NewServiceWithRepository(repo Repository, mailer MailSender) *Service {
	return &Service{
		repo:          repo,
		mailer:        mailer,
		defaultConfig: LoadPasswordResetSMTPConfig(),
	}
}

func (s *Service) repository() (Repository, error) {
	if s == nil || s.repo == nil {
		return nil, errEmailRepositoryNotConfigured
	}
	return s.repo, nil
}

func (s *Service) mailSender() (MailSender, error) {
	if s == nil || s.mailer == nil {
		return nil, errEmailMailerNotConfigured
	}
	return s.mailer, nil
}

// GetSMTPConfig retrieves a tenant's SMTP settings for display. A tenant password is never decrypted here.
func (s *Service) GetSMTPConfig(ctx context.Context, tenantID string) (*SMTPConfig, error) {
	return s.smtpConfig(ctx, tenantID, false)
}

// deliveryConfig is GetSMTPConfig with the tenant password decrypted, for sending only.
func (s *Service) deliveryConfig(ctx context.Context, tenantID string) (*SMTPConfig, error) {
	return s.smtpConfig(ctx, tenantID, true)
}

func (s *Service) smtpConfig(ctx context.Context, tenantID string, withPassword bool) (*SMTPConfig, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}

	settingsJSON, err := repo.GetTenantSettings(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant settings: %w", err)
	}

	config, err := ParseSMTPConfig(settingsJSON)
	if err != nil {
		return nil, fmt.Errorf("failed to parse SMTP config: %w", err)
	}
	if withPassword && config.IsConfigured() {
		if config.Password, err = s.openPassword(ctx, repo, tenantID, settingsJSON); err != nil {
			return nil, err
		}
	}

	// Fall back to env-var default config if tenant hasn't customized SMTP
	if !config.IsConfigured() && s.defaultConfig != nil && s.defaultConfig.IsConfigured() {
		fallback := *s.defaultConfig
		fallback.IsDefault = true
		return &fallback, nil
	}

	return config, nil
}

// UpdateSMTPConfig updates SMTP configuration for a tenant
func (s *Service) UpdateSMTPConfig(ctx context.Context, tenantID string, req *UpdateSMTPConfigRequest) error {
	repo, err := s.repository()
	if err != nil {
		return err
	}

	// Confirms the tenant exists; the stored values are not reused.
	if _, err := repo.GetTenantSettings(ctx, tenantID); err != nil {
		return fmt.Errorf("failed to get tenant settings: %w", err)
	}

	var sealed *SealedPassword
	if req.Password != "" {
		if sealed, err = s.sealPassword(ctx, tenantID, req.Password); err != nil {
			return err
		}
	}

	// Write only the SMTP keys; the repository merges them into the current row.
	newSettingsJSON, err := mergeSMTPConfig([]byte(`{}`), req, sealed)
	if err != nil {
		return fmt.Errorf("failed to marshal settings: %w", err)
	}

	if err := repo.UpdateTenantSettings(ctx, tenantID, newSettingsJSON); err != nil {
		return fmt.Errorf("failed to update settings: %w", err)
	}

	return nil
}

// TestSMTP tests the SMTP configuration
func (s *Service) TestSMTP(ctx context.Context, tenantID string, recipientEmail string) (*TestSMTPResponse, error) {
	config, err := s.deliveryConfig(ctx, tenantID)
	if err != nil {
		return &TestSMTPResponse{Success: false, Message: err.Error()}, nil
	}

	if !config.IsConfigured() {
		return &TestSMTPResponse{Success: false, Message: "SMTP is not configured"}, nil
	}

	m, err := NewMsg(config, Message{
		To:      recipientEmail,
		Subject: "Test Email from Linchpin",
		Text:    "This is a test email to verify your SMTP configuration is working correctly.",
	})
	if err != nil {
		return &TestSMTPResponse{Success: false, Message: err.Error()}, nil
	}

	mailer, err := s.mailSender()
	if err != nil {
		return &TestSMTPResponse{Success: false, Message: err.Error()}, nil
	}

	// Send test email
	if err := mailer.SendMail(config, m); err != nil {
		return &TestSMTPResponse{Success: false, Message: fmt.Sprintf("failed to send: %v", err)}, nil
	}

	return &TestSMTPResponse{Success: true, Message: "Test email sent successfully"}, nil
}

// Message is one outgoing email. With both bodies set, HTML is the preferred part and Text the fallback.
type Message struct {
	To      string
	ToName  string
	ReplyTo string
	Subject string
	Text    string
	HTML    string
}

// NewMsg builds a message from the configured sender, so every caller formats addresses and bodies the same way.
func NewMsg(config *SMTPConfig, msg Message) (*mail.Msg, error) {
	m := mail.NewMsg()
	if err := m.FromFormat(strings.TrimSpace(config.FromName), config.FromEmail); err != nil {
		return nil, fmt.Errorf("invalid from address: %w", err)
	}
	if err := m.AddToFormat(strings.TrimSpace(msg.ToName), msg.To); err != nil {
		return nil, fmt.Errorf("invalid recipient address: %w", err)
	}
	if msg.ReplyTo != "" {
		if err := m.ReplyTo(msg.ReplyTo); err != nil {
			return nil, fmt.Errorf("invalid reply-to address: %w", err)
		}
	}
	m.Subject(msg.Subject)
	switch {
	case msg.HTML == "":
		m.SetBodyString(mail.TypeTextPlain, msg.Text)
	case msg.Text == "":
		m.SetBodyString(mail.TypeTextHTML, msg.HTML)
	default:
		m.SetBodyString(mail.TypeTextPlain, msg.Text)
		m.AddAlternativeString(mail.TypeTextHTML, msg.HTML)
	}
	return m, nil
}

// SendEmail sends a message with the tenant's SMTP settings and records it in the email log.
func (s *Service) SendEmail(ctx context.Context, schemaName, tenantID, emailType string, msg Message) (*EmailSentResponse, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}

	config, err := s.deliveryConfig(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to get SMTP config: %w", err)
	}
	if !config.IsConfigured() {
		return nil, fmt.Errorf("SMTP is not configured for this organization")
	}

	logID := uuid.New().String()
	emailLog := &EmailLog{
		ID:             logID,
		TenantID:       tenantID,
		EmailType:      emailType,
		RecipientEmail: msg.To,
		RecipientName:  msg.ToName,
		Subject:        msg.Subject,
		Status:         StatusPending,
	}
	if err := repo.CreateEmailLog(ctx, schemaName, emailLog); err != nil {
		return nil, fmt.Errorf("failed to create email log: %w", err)
	}

	m, err := NewMsg(config, msg)
	if err != nil {
		return s.logEmailError(ctx, schemaName, logID, err)
	}
	mailer, err := s.mailSender()
	if err != nil {
		return s.logEmailError(ctx, schemaName, logID, err)
	}
	if err := mailer.SendMail(config, m); err != nil {
		return s.logEmailError(ctx, schemaName, logID, err)
	}

	now := time.Now()
	if err := repo.UpdateEmailLogStatus(ctx, schemaName, logID, StatusSent, &now, ""); err != nil {
		// The email was sent; only the log update failed.
		fmt.Printf("failed to update email log: %v\n", err)
	}

	return &EmailSentResponse{
		Success: true,
		LogID:   logID,
		Message: "Email sent successfully",
	}, nil
}

// logEmailError logs an email error and returns the response
func (s *Service) logEmailError(ctx context.Context, schemaName string, logID string, sendErr error) (*EmailSentResponse, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, fmt.Errorf("failed to send email: %w", sendErr)
	}

	if err := repo.UpdateEmailLogStatus(ctx, schemaName, logID, StatusFailed, nil, sendErr.Error()); err != nil {
		fmt.Printf("failed to update email log: %v\n", err)
	}
	return nil, fmt.Errorf("failed to send email: %w", sendErr)
}

// GetEmailLog retrieves email logs for a tenant
func (s *Service) GetEmailLog(ctx context.Context, schemaName string, tenantID string, limit int) ([]EmailLog, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}

	logs, err := repo.GetEmailLog(ctx, schemaName, tenantID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to get email log: %w", err)
	}
	return logs, nil
}
