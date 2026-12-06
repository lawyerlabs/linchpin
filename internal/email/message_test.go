package email

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderMsg(t *testing.T, config *SMTPConfig, msg Message) string {
	t.Helper()
	m, err := NewMsg(config, msg)
	require.NoError(t, err)
	var buf bytes.Buffer
	_, err = m.WriteTo(&buf)
	require.NoError(t, err)
	return buf.String()
}

func TestNewMsgPrefersHTMLWithTextFallback(t *testing.T) {
	out := renderMsg(t, &SMTPConfig{FromEmail: "firm@example.com", FromName: "Firm"}, Message{
		To: "client@example.com", ToName: "Client", ReplyTo: "lawyer@example.com",
		Subject: "Hello", Text: "plain body", HTML: "<p>html body</p>",
	})

	assert.Contains(t, out, `From: "Firm" <firm@example.com>`)
	assert.Contains(t, out, `To: "Client" <client@example.com>`)
	assert.Contains(t, out, "Reply-To: <lawyer@example.com>")
	assert.Contains(t, out, "Subject: Hello")
	assert.Contains(t, out, "multipart/alternative")
	// In multipart/alternative the last part is the preferred one.
	assert.Less(t, strings.Index(out, "text/plain"), strings.Index(out, "text/html"))
}

func TestNewMsgSingleBodies(t *testing.T) {
	config := &SMTPConfig{FromEmail: "firm@example.com"}

	text := renderMsg(t, config, Message{To: "client@example.com", Subject: "s", Text: "plain only"})
	assert.Contains(t, text, "From: <firm@example.com>")
	assert.Contains(t, text, "text/plain")
	assert.NotContains(t, text, "text/html")
	assert.NotContains(t, text, "Reply-To")

	html := renderMsg(t, config, Message{To: "client@example.com", Subject: "s", HTML: "<p>html only</p>"})
	assert.Contains(t, html, "text/html")
	assert.NotContains(t, html, "text/plain")
}

func TestNewMsgRejectsBadAddresses(t *testing.T) {
	good := &SMTPConfig{FromEmail: "firm@example.com"}
	for name, tc := range map[string]struct {
		config *SMTPConfig
		msg    Message
		want   string
	}{
		"from":     {&SMTPConfig{FromEmail: "not an address"}, Message{To: "client@example.com"}, "invalid from address"},
		"to":       {good, Message{To: "not an address"}, "invalid recipient address"},
		"reply-to": {good, Message{To: "client@example.com", ReplyTo: "not an address"}, "invalid reply-to address"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewMsg(tc.config, tc.msg)
			require.ErrorContains(t, err, tc.want)
		})
	}
}
