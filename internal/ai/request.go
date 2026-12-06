package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Limits on a single chat request. They bound token cost per call; the
// frontend trims history to MaxHistoryMessages before sending.
const (
	MaxRequestBytes    = 256 << 10
	MaxHistoryMessages = 20
	MaxMessageRunes    = 8000
	MaxAttachments     = 5
	maxAttachmentLabel = 200
)

// Attachment points the assistant at a record the user picked. It carries no
// record content: the model reads the record through its tools, which apply the
// user's visibility rules. Label is display text the user chose, as trusted as
// the message itself.
type Attachment struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

// AttachmentTypes lists what each agent can read by exact ID with its own tools.
var AttachmentTypes = map[string][]string{
	MatterAssistant: {"matter", "task"},
}

// ErrInvalidRequest marks a chat request rejected before any LLM call.
var ErrInvalidRequest = errors.New("invalid chat request")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// validate checks client-controlled fields. History may only replay plain
// user/assistant turns: system and tool messages are server-authored.
func (r *ChatRequest) validate() error {
	if r.Agent != "" && !KnownProfile(r.Agent) {
		return invalid("unknown agent")
	}
	if r.SendFeedback && r.Agent != ProductFeedback {
		return invalid("feedback can only be sent through Product Feedback")
	}
	if r.Message == "" {
		return invalid("message is required")
	}
	if utf8.RuneCountInString(r.Message) > MaxMessageRunes {
		return invalid("message exceeds %d characters", MaxMessageRunes)
	}
	if err := r.validateAttachments("attachments", r.Attachments); err != nil {
		return err
	}
	if len(r.History) > MaxHistoryMessages {
		return invalid("history exceeds %d messages", MaxHistoryMessages)
	}
	for i, m := range r.History {
		if m.Role != "user" && m.Role != "assistant" {
			return invalid("history[%d]: role %q is not allowed", i, m.Role)
		}
		if m.ToolCallID != "" || len(m.ToolCalls) > 0 {
			return invalid("history[%d]: tool fields are not allowed", i)
		}
		if utf8.RuneCountInString(m.Content) > MaxMessageRunes {
			return invalid("history[%d] exceeds %d characters", i, MaxMessageRunes)
		}
		if len(m.Attachments) > 0 && m.Role != "user" {
			return invalid("history[%d]: only user turns carry attachments", i)
		}
		if err := r.validateAttachments(fmt.Sprintf("history[%d].attachments", i), m.Attachments); err != nil {
			return err
		}
	}
	return nil
}

func (r *ChatRequest) validateAttachments(field string, list []Attachment) error {
	if len(list) > MaxAttachments {
		return invalid("%s exceed %d", field, MaxAttachments)
	}
	for i, att := range list {
		if !slices.Contains(AttachmentTypes[r.Agent], att.Type) {
			return invalid("%s[%d]: type %q is not allowed", field, i, att.Type)
		}
		if uuid.Validate(att.ID) != nil {
			return invalid("%s[%d]: id must be a UUID", field, i)
		}
		if utf8.RuneCountInString(att.Label) > maxAttachmentLabel {
			return invalid("%s[%d]: label exceeds %d characters", field, i, maxAttachmentLabel)
		}
	}
	return nil
}

// withAttachments appends attached record references to a user message.
// Labels stay out: they are record names other users may have written.
func withAttachments(content string, list []Attachment) string {
	if len(list) == 0 {
		return content
	}
	refs := make([]map[string]string, len(list))
	for i, att := range list {
		refs[i] = map[string]string{"type": att.Type, "id": att.ID}
	}
	out, _ := json.Marshal(refs) // plain strings; cannot fail
	return content + "\n\nAttached records (read them with your tools before answering): " + string(out)
}
