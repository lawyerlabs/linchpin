package ai

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// Limits on a single chat request. They bound token cost per call; the
// frontend trims history to MaxHistoryMessages before sending.
const (
	MaxRequestBytes    = 256 << 10
	MaxHistoryMessages = 20
	MaxMessageRunes    = 8000
	// MaxAttachments bounds record references on one saved module turn.
	MaxAttachments = 5
)

// Attachment is a record reference on a saved assistant-module turn. Core chat does
// not accept attachments; the host history stores them for the module.
type Attachment struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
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
	if r.Message == "" {
		return invalid("message is required")
	}
	if utf8.RuneCountInString(r.Message) > MaxMessageRunes {
		return invalid("message exceeds %d characters", MaxMessageRunes)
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
		if len(m.Attachments) > 0 {
			return invalid("history[%d]: attachments are not allowed", i)
		}
	}
	return nil
}
