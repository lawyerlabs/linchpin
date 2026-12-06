package feedback

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"testing"

	"github.com/stretchr/testify/require"
	gomail "github.com/wneessen/go-mail"

	"github.com/lawyerlabs/linchpin/internal/email"
)

type receiptMemory struct {
	receipt *deliveryReceipt
}

func (r *receiptMemory) Reserve(_ context.Context, entry *deliveryReceipt) (bool, error) {
	if r.receipt != nil {
		entry.Fingerprint = r.receipt.Fingerprint
		entry.Sent = r.receipt.Sent
		return false, nil
	}
	copy := *entry
	r.receipt = &copy
	return true, nil
}

func (r *receiptMemory) MarkSent(_ context.Context, _ *deliveryReceipt) error {
	r.receipt.Sent = true
	return nil
}

func (r *receiptMemory) Release(_ context.Context, _ *deliveryReceipt) error {
	r.receipt = nil
	return nil
}

type captureMailer struct {
	attempts int
	failure  error
	message  *gomail.Msg
}

func (m *captureMailer) SendMail(_ *email.SMTPConfig, message *gomail.Msg) error {
	m.attempts++
	m.message = message
	return m.failure
}

func TestFeedbackDeliversApprovedContentsAndDeduplicates(t *testing.T) {
	repo := &receiptMemory{}
	mailer := &captureMailer{}
	service := &Service{
		repo: repo, mailer: mailer,
		config: &email.SMTPConfig{FromEmail: "linchpin@example.test"}, recipient: "product@example.test",
	}
	report := Report{
		ID: "d9beecc5-669a-483b-887e-a729e1405758", TenantID: "tenant", UserID: "user",
		Text: "The logo preview crops the image. I expected it to fit.", Page: "Settings", ReplyTo: "tester@example.test",
	}
	ctx := context.Background()
	require.NoError(t, service.Send(ctx, report))
	require.NoError(t, service.Send(ctx, report))
	require.Equal(t, 1, mailer.attempts)

	var wire bytes.Buffer
	_, err := mailer.message.WriteTo(&wire)
	require.NoError(t, err)
	message, err := mail.ReadMessage(&wire)
	require.NoError(t, err)
	recipient, err := mail.ParseAddress(message.Header.Get("To"))
	require.NoError(t, err)
	require.Equal(t, "product@example.test", recipient.Address)
	reply, err := mail.ParseAddress(message.Header.Get("Reply-To"))
	require.NoError(t, err)
	require.Equal(t, "tester@example.test", reply.Address)
	data, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	require.NoError(t, err)
	require.Equal(t, report.Text+"\r\n\r\nPage: Settings", string(bytes.TrimRight(data, "\r\n")))

	report.Text = "Another report"
	require.ErrorIs(t, service.Send(ctx, report), ErrChangedReport)
	require.Equal(t, 1, mailer.attempts)
}

func TestFeedbackRetriesKnownFailuresAndNeverResendsPendingReceipt(t *testing.T) {
	repo := &receiptMemory{}
	mailer := &captureMailer{failure: errors.New("unable to connect")}
	service := &Service{
		repo: repo, mailer: mailer,
		config: &email.SMTPConfig{FromEmail: "linchpin@example.test"}, recipient: "product@example.test",
	}
	ctx := context.Background()
	report := Report{ID: "bd3377bb-0a97-44f1-9be5-214c25dd8232", Text: "Approved report"}
	require.ErrorIs(t, service.Send(ctx, report), ErrRejected)
	require.Nil(t, repo.receipt)

	mailer.failure = nil
	require.NoError(t, service.Send(ctx, report))
	require.Equal(t, 2, mailer.attempts)

	repo.receipt.Sent = false
	require.ErrorIs(t, service.Send(ctx, report), ErrUncertain)
	require.Equal(t, 2, mailer.attempts)

	report.Page = "https://example.test/private/matter"
	require.ErrorIs(t, service.Send(ctx, report), ErrInvalidReport)
	require.Equal(t, 2, mailer.attempts)
}
