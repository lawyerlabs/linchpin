package moduleapi

import (
	"context"
	"time"
)

// AIServices exposes the narrow host services an assistant module needs. Every
// method binds to the authenticated workspace and user in ctx and returns an
// error when ctx has none. It is separate from Services so existing modules
// keep their current surface.
type AIServices interface {
	Matters() Matters
	ChatHistory() ChatHistory
	ChatModel() ChatModel
}

// MatterSummary is a matter visible to the signed-in user. ClientName is set by
// Search only; Get leaves it empty.
type MatterSummary struct {
	ID         string
	Name       string
	ContactID  string
	ClientName string
}

// Matters returns only matters the signed-in user may see.
type Matters interface {
	Search(ctx context.Context, query string) ([]MatterSummary, error)
	Get(ctx context.Context, id string) (*MatterSummary, error)
}

// ConversationSummary carries no tool arguments or actionable proposals.
type ConversationSummary struct {
	ID        string
	Agent     string
	Title     string
	UpdatedAt time.Time
}

// Attachment points at a record the user picked. It carries no record content.
type Attachment struct {
	Type, ID string
}

// ChatMessage is one saved turn message.
type ChatMessage struct {
	Role        string
	Content     string
	Attachments []Attachment
}

// ChatHistory lists and reads the signed-in user's saved conversations.
// agents limits results to the given agent IDs.
type ChatHistory interface {
	List(ctx context.Context, agents []string) ([]ConversationSummary, error)
	Messages(ctx context.Context, id string, agents []string) ([]ChatMessage, error)
	Delete(ctx context.Context, id string) error
}

// ToolFunction describes a callable tool to the model.
type ToolFunction struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// ToolDef is an OpenAI-format tool definition.
type ToolDef struct {
	Type     string // always "function"
	Function ToolFunction
}

// ToolCallFunction holds the name and JSON-encoded arguments of a model call.
type ToolCallFunction struct {
	Name      string
	Arguments string
}

// ToolCall is a model-requested function call.
type ToolCall struct {
	ID       string
	Type     string
	Function ToolCallFunction
}

// ModelMessage is one message sent to the model.
type ModelMessage struct {
	Role        string
	Content     string
	ToolCallID  string
	ToolCalls   []ToolCall
	Attachments []Attachment
}

// ModelResponse is a parsed chat completion reply.
type ModelResponse struct {
	Content   string
	ToolCalls []ToolCall
}

// ModelDelta receives one fragment of reply text as it streams. Returning an
// error aborts the call.
type ModelDelta func(text string) error

// ChatModel runs one streaming chat completion with the model assigned to
// agentID in the signed-in workspace. The host resolves the provider and key.
type ChatModel interface {
	ChatStream(ctx context.Context, agentID string, messages []ModelMessage, tools []ToolDef, onDelta ModelDelta) (*ModelResponse, error)
}
