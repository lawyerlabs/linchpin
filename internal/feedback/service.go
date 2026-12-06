package feedback

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	gomail "github.com/wneessen/go-mail"

	"github.com/lawyerlabs/linchpin/internal/email"
)

var (
	ErrInvalidReport = errors.New("invalid feedback report")
	ErrChangedReport = errors.New("this feedback ID already has a different report")
	ErrRejected      = errors.New("feedback could not be delivered. Try again")
	ErrUncertain     = errors.New("delivery could not be confirmed. This report may have already been sent")
)

type Report struct {
	ID       string
	TenantID string
	UserID   string
	Text     string
	Page     string
	ReplyTo  string
}

// Service sends explicitly approved text to one installation-managed mailbox.
type Service struct {
	repo      repository
	mailer    email.MailSender
	config    *email.SMTPConfig
	recipient string
}

func NewService(repo *Repository, mailer email.MailSender, config *email.SMTPConfig, recipient string) (*Service, error) {
	if strings.TrimSpace(recipient) == "" {
		return nil, nil
	}
	address, err := mail.ParseAddress(recipient)
	if err != nil {
		return nil, errors.New("invalid AI_FEEDBACK_RECIPIENT")
	}
	if config == nil {
		return nil, errors.New("AI_FEEDBACK_RECIPIENT requires installation SMTP configuration")
	}
	return &Service{repo: repo, mailer: mailer, config: config, recipient: address.Address}, nil
}

func (s *Service) Recipient() string {
	if s == nil {
		return ""
	}
	return s.recipient
}

func (s *Service) Send(ctx context.Context, report Report) error {
	id, err := uuid.Parse(report.ID)
	if err != nil || id == uuid.Nil || strings.TrimSpace(report.Text) == "" || utf8.RuneCountInString(report.Text) > 8000 {
		return ErrInvalidReport
	}
	report.ID = id.String()
	if report.Page != "" && !slices.Contains([]string{"Dashboard", "Matters", "Tasks", "Contacts", "Settings"}, report.Page) {
		return ErrInvalidReport
	}
	if report.ReplyTo != "" {
		if _, err := mail.ParseAddress(report.ReplyTo); err != nil {
			return ErrInvalidReport
		}
	}
	body := report.Text
	if report.Page != "" {
		body += "\n\nPage: " + report.Page
	}
	message, err := email.NewMsg(s.config, email.Message{To: s.recipient, ReplyTo: report.ReplyTo, Subject: "Linchpin product feedback", Text: body})
	if err != nil {
		return fmt.Errorf("build feedback email: %w", err)
	}

	fingerprintInput, err := json.Marshal([]string{report.Text, report.Page, report.ReplyTo})
	if err != nil {
		return err
	}
	receipt := newReceipt(report, sha256.Sum256(fingerprintInput))
	created, err := s.repo.Reserve(ctx, &receipt)
	if err != nil {
		return err
	}
	if !created {
		return receipt.result()
	}

	// Finalize the receipt even when the browser disconnects. An unconfirmed
	// SMTP acceptance keeps the reservation so a retry cannot send twice.
	finalize := func(write func(context.Context, *deliveryReceipt) error) error {
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return write(finishCtx, &receipt)
	}
	err = s.mailer.SendMail(s.config, message)
	if err == nil || message.IsDelivered() {
		if err := finalize(s.repo.MarkSent); err != nil {
			return errors.Join(ErrUncertain, err)
		}
		return nil
	}
	var sendErr *gomail.SendError
	if errors.As(message.SendError(), &sendErr) && sendErr.Reason == gomail.ErrSMTPDataClose {
		if code := sendErr.ErrorCode(); code < 400 || code > 599 {
			return ErrUncertain
		}
	}
	if err := finalize(s.repo.Release); err != nil {
		return errors.Join(ErrUncertain, err)
	}
	return ErrRejected
}
