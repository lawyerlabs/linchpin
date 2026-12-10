package moduleapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Host service errors. Host methods return or wrap these, so callers can use errors.Is.
var (
	// ErrNotFound means the record is missing or hidden from the signed-in user.
	ErrNotFound          = errors.New("not found")
	ErrFinanceSharingOff = errors.New("finance assistant provider access is off")
	// ErrAIOff means the workspace AI switch is off.
	ErrAIOff = errors.New("AI is turned off for this workspace")
	// ErrSessionRequired means the call needs an interactive signed-in session, not an API
	// token. It is also wrapped when private data is refused on the public demo.
	ErrSessionRequired = errors.New("signed-in session required")
	// ErrWorkspaceRequired means ctx carries no authenticated workspace and user.
	ErrWorkspaceRequired = errors.New("authenticated workspace required")
	// ErrInvalid means the host rejected the arguments.
	ErrInvalid = errors.New("invalid request")
	// ErrForbidden means the acting user may see the record but not change it.
	ErrForbidden = errors.New("forbidden")
	// ErrProviderUnavailable means the workspace AI provider is not configured or its
	// data-sharing acknowledgement is missing.
	ErrProviderUnavailable = errors.New("workspace AI provider unavailable")
)

// AIServices exposes the narrow host services an assistant module needs. Every
// method binds to the authenticated workspace and user in ctx and returns
// ErrWorkspaceRequired when ctx has none. Route handlers reach it through
// Services.AI().
type AIServices interface {
	Matters() Matters
	ChatHistory() ChatHistory
	ChatModel() ChatModel
	// FinanceChatModel revalidates sharing and previously read records immediately before provider dispatch.
	FinanceChatModel(revalidateReads func() error) ChatModel
	DraftModel() DraftModel
	Tasks() Tasks
	ReadTools(ctx context.Context) ([]ToolDef, error)
	InvokeReadTool(ctx context.Context, name string, arguments json.RawMessage) (json.RawMessage, error)
	CheckFinanceAssistant(ctx context.Context, propose bool) error
	// AgentEnabled reports the workspace's per-agent switch (settings.chat_agents) for a
	// chat agent ID such as "matter" or "feedback". An agent unset in settings counts as
	// enabled. The AI off switch is checked separately and still applies: a true result
	// does not mean model calls are allowed. An unknown agent ID returns ErrInvalid.
	AgentEnabled(ctx context.Context, agentID string) (bool, error)
}

// AIReadTool is a module-declared read-only tool. The host authorizes invocation and
// supplies services scoped to the owning module and authenticated session.
type AIReadTool struct {
	Definition ToolDef
	Invoke     func(context.Context, Services, json.RawMessage) (json.RawMessage, error)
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

// ChatHistory lists, reads and writes the signed-in user's saved conversations.
// agents limits results to the given agent IDs. A missing, expired, deleted or
// filtered-out conversation returns ErrNotFound.
type ChatHistory interface {
	List(ctx context.Context, agents []string) ([]ConversationSummary, error)
	Messages(ctx context.Context, id string, agents []string) ([]ChatMessage, error)
	// Check reports whether the conversation can still be continued.
	Check(ctx context.Context, id string, agents []string) error
	// Append saves one completed turn and returns the conversation ID. An empty
	// conversationID starts a new conversation. An expired or deleted one is not recreated.
	// An empty agent or question, or one over the host's size limits, returns ErrInvalid.
	Append(ctx context.Context, conversationID, agent, question, answer string, attachments []Attachment) (string, error)
	// Delete removes the conversation only when its agent is in agents. nil or
	// empty agents deletes nothing.
	Delete(ctx context.Context, id string, agents []string) error
}

// Task is a task the signed-in user may see. AssigneeUserID and DueDate
// (YYYY-MM-DD) are empty when unset.
type Task struct {
	ID, MatterID, BoardID, ColumnID string
	Title, Description              string
	AssigneeUserID, DueDate         string
	WholeMatter, HighPriority       bool
}

// TaskPage is one page of tasks and the filtered total.
type TaskPage struct {
	Items []Task
	Total int64
}

// Tasks reads tasks with the signed-in user's matter visibility. limit 0 means
// the host default (50); the maximum is 200.
type Tasks interface {
	ListMatter(ctx context.Context, matterID string, limit, offset int) (TaskPage, error)
	// MyDeadlines lists the user's incomplete assigned tasks. period is "overdue"
	// or "upcoming"; upcoming includes today in the workspace timezone. Any other
	// period or a bad limit returns ErrInvalid.
	MyDeadlines(ctx context.Context, period string, limit, offset int) (TaskPage, error)
	Get(ctx context.Context, id string) (*Task, error)
}

// DeadlineTasks is given only to the calendar module (ADR-015), by asserting its
// Services. Each call acts as userID with that user's matter visibility and write
// checks. In a route, userID must be the signed-in user; in a module job, any active
// member of the job's workspace. Dates are YYYY-MM-DD.
type DeadlineTasks interface {
	// UserDeadlines lists userID's incomplete assigned tasks due from from to to,
	// inclusive. limit 0 means the host default (50); the maximum is 200.
	UserDeadlines(ctx context.Context, userID, from, to string, limit, offset int) (TaskPage, error)
	// SetDueDate moves a task's due date as userID and records the task event.
	SetDueDate(ctx context.Context, userID, taskID, due string) (*Task, error)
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

// DraftFile is a source file the host authorized for one agent draft.
type DraftFile struct {
	ID, Name, ContentType string
	Data                  []byte
}

// DraftInput is the task context the host gathers for one agent draft. Practice is the
// firm's own description of its practice, set during onboarding.
type DraftInput struct {
	Instructions, Task, Description, Matter, Client, PreviousDraft, ReviewFeedback string
	Practice                                                                       string
	Files                                                                          []DraftFile
}

// ContentPart is one part of a draft request. Set Text or File. The host sends a UTF-8
// text or JSON file as text, a PNG, JPEG or WebP file as an image, and any other file as
// a file attachment.
type ContentPart struct {
	Text string
	File *DraftFile
}

// DraftModel runs one non-streaming completion on the workspace's default AI provider
// entry and model. The host resolves credentials, checks the acknowledgement and audits
// the call. It returns ErrAIOff when the workspace switch is off, ErrProviderUnavailable
// when the provider cannot be reached or is not configured, and another error for an
// empty, truncated or tool-calling reply (the host maps that to 502).
type DraftModel interface {
	Generate(ctx context.Context, system string, parts []ContentPart) (string, error)
}
