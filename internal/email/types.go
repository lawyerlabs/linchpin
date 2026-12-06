package email

import (
	"errors"
	"time"
)

// EmailStatus represents the status of an email
type EmailStatus string

const (
	StatusPending EmailStatus = "PENDING"
	StatusSent    EmailStatus = "SENT"
	StatusFailed  EmailStatus = "FAILED"
)

// SMTPConfig holds SMTP server configuration
type SMTPConfig struct {
	Host              string `json:"smtp_host"`
	Port              int    `json:"smtp_port"`
	Username          string `json:"smtp_username"`
	Password          string `json:"smtp_password,omitempty"`
	PasswordEncrypted string `json:"-"`
	FromEmail         string `json:"smtp_from_email"`
	FromName          string `json:"smtp_from_name"`
	UseTLS            bool   `json:"smtp_use_tls"`
	// IsDefault is set by GetSMTPConfig when the config came from env-var
	// defaults rather than tenant settings. Never persisted.
	IsDefault bool `json:"is_default,omitempty"`
}

// Validate validates the SMTP configuration
func (c *SMTPConfig) Validate() error {
	if c.Host == "" {
		return errors.New("SMTP host is required")
	}
	if c.Port <= 0 || c.Port > 65535 {
		return errors.New("invalid SMTP port")
	}
	if c.FromEmail == "" {
		return errors.New("from email is required")
	}
	return nil
}

// IsConfigured returns true if SMTP is configured
func (c *SMTPConfig) IsConfigured() bool {
	return c.Host != "" && c.Port > 0 && c.FromEmail != ""
}

// EmailLog represents a sent email log entry
type EmailLog struct {
	ID             string      `json:"id"`
	TenantID       string      `json:"tenant_id"`
	EmailType      string      `json:"email_type"`
	RecipientEmail string      `json:"recipient_email"`
	RecipientName  string      `json:"recipient_name,omitempty"`
	Subject        string      `json:"subject"`
	Status         EmailStatus `json:"status"`
	SentAt         *time.Time  `json:"sent_at,omitempty"`
	ErrorMessage   string      `json:"error_message,omitempty"`
	CreatedAt      time.Time   `json:"created_at"`
}

// UpdateSMTPConfigRequest represents a request to update SMTP settings
type UpdateSMTPConfigRequest struct {
	Host      string `json:"smtp_host"`
	Port      int    `json:"smtp_port"`
	Username  string `json:"smtp_username"`
	Password  string `json:"smtp_password,omitempty"`
	FromEmail string `json:"smtp_from_email"`
	FromName  string `json:"smtp_from_name"`
	UseTLS    bool   `json:"smtp_use_tls"`
}

// TestSMTPRequest represents a request to test SMTP configuration
type TestSMTPRequest struct {
	RecipientEmail string `json:"recipient_email"`
}

// TestSMTPResponse represents the response from a SMTP test
type TestSMTPResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// EmailSentResponse represents the response after sending an email
type EmailSentResponse struct {
	Success bool   `json:"success"`
	LogID   string `json:"log_id"`
	Message string `json:"message"`
}
