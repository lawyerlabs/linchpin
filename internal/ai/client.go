// Package ai provides a thin stdlib-only client for OpenAI-compatible chat endpoints.
package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Message is a single chat message.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	// Attachments on a replayed or saved user turn. Folded into Content before the model call.
	Attachments []Attachment `json:"attachments,omitempty"`
}

// ToolCall is a model-requested function call.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

// FunctionCall holds the name and JSON-encoded arguments.
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolDef is an OpenAI-format tool definition.
type ToolDef struct {
	Type     string       `json:"type"` // always "function"
	Function FunctionSpec `json:"function"`
}

// FunctionSpec describes a callable tool.
type FunctionSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Response is a parsed chat completion reply.
type Response struct {
	finishReason string
	Content      string     // non-empty on a text reply
	ToolCalls    []ToolCall // non-empty when model wants to call tools
}

// Chatter abstracts the LLM call so tests can stub it.
// model overrides the client's default when non-empty.
type Chatter interface {
	Chat(ctx context.Context, messages []Message, tools []ToolDef, model string) (*Response, error)
}

// DeltaFunc receives one fragment of reply text as it streams. Returning an
// error aborts the call.
type DeltaFunc func(text string) error

// StreamChatter is a Chatter that can also stream reply text. The agent uses
// it when the caller wants deltas; a plain Chatter still works and its whole
// reply is forwarded as one delta.
type StreamChatter interface {
	Chatter
	ChatStream(ctx context.Context, messages []Message, tools []ToolDef, model string, onDelta DeltaFunc) (*Response, error)
}

// Client is a thin stdlib-only OpenAI-compatible client.
type Client struct {
	baseURL    string
	apiKey     string
	model      string
	httpClient *http.Client
}

// NewClient creates a Client. baseURL is the endpoint root (e.g. https://omni.romeshh.com).
// A trailing /v1 is stripped and re-added per-call.
func NewClient(baseURL, apiKey, model string, timeoutSec int) *Client {
	return &Client{
		baseURL: strings.TrimSuffix(strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/v1"), "/"),
		apiKey:  apiKey,
		model:   model,
		httpClient: &http.Client{
			Timeout: time.Duration(timeoutSec) * time.Second,
		},
	}
}

// NewWorkspaceClient builds a chat client for a workspace provider entry. It
// applies the same destination checks as workspace drafts.
func NewWorkspaceClient(endpoint, key, model, trustedEndpoint string) (*Client, error) {
	httpClient, base, err := newProviderHTTPClient(endpoint, key, model, trustedEndpoint, 60*time.Second)
	if err != nil {
		return nil, err
	}
	return &Client{baseURL: base, apiKey: key, model: model, httpClient: httpClient}, nil
}

// maxModelIDs and maxModelsBody bound a /v1/models reply from a provider.
const (
	maxModelIDs   = 200
	maxModelsBody = 1 << 20
)

// Models lists the model IDs the provider reports at /v1/models.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/models", nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", "linchpin/1.0")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("models request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models status %d", resp.StatusCode)
	}
	var raw struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxModelsBody)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}
	ids := make([]string, 0, min(len(raw.Data), maxModelIDs))
	for _, m := range raw.Data {
		if m.ID == "" {
			continue
		}
		ids = append(ids, m.ID)
		if len(ids) == maxModelIDs {
			break
		}
	}
	return ids, nil
}

// Chat sends a chat/completions request. tools may be nil.
// model overrides the client's configured default when non-empty.
func (c *Client) Chat(ctx context.Context, messages []Message, tools []ToolDef, model string) (*Response, error) {
	resp, err := c.post(ctx, messages, tools, model, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decodeCompletion(resp.Body)
}

// ChatStream sends a streaming chat/completions request and calls onDelta
// with each text fragment as it arrives. Tool-call fragments are assembled by
// index and returned in the final Response. Canceling ctx aborts the upstream
// request. A gateway that ignores stream:true and answers with plain JSON is
// handled too: its whole text is passed to onDelta once.
func (c *Client) ChatStream(ctx context.Context, messages []Message, tools []ToolDef, model string, onDelta DeltaFunc) (*Response, error) {
	resp, err := c.post(ctx, messages, tools, model, true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		out, err := decodeCompletion(resp.Body)
		if err != nil {
			return nil, err
		}
		if out.Content != "" && len(out.ToolCalls) == 0 && onDelta != nil {
			if err := onDelta(out.Content); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return readCompletionStream(ctx, resp.Body, onDelta)
}

// post sends the chat/completions request and returns the response once the
// status is known to be successful. The caller closes the body.
func (c *Client) post(ctx context.Context, messages []Message, tools []ToolDef, model string, stream bool) (*http.Response, error) {
	m := c.model
	if model != "" {
		m = model
	}
	body := map[string]any{
		"model":    m,
		"messages": messages,
	}
	if len(tools) > 0 {
		body["tools"] = tools
		body["tool_choice"] = "auto"
	}
	if stream {
		body["stream"] = true
	}

	b, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/chat/completions", bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "linchpin/1.0")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("omni request: %w", err)
	}
	if resp.StatusCode >= 400 {
		defer func() { _ = resp.Body.Close() }()
		var errBody map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&errBody)
		return nil, fmt.Errorf("omni %d: %v", resp.StatusCode, errBody)
	}
	return resp, nil
}

func decodeCompletion(r io.Reader) (*Response, error) {
	var raw struct {
		Choices []struct {
			Message      Message `json:"message"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if len(raw.Choices) == 0 {
		return nil, fmt.Errorf("empty choices in response")
	}
	msg := raw.Choices[0].Message
	return &Response{Content: msg.Content, ToolCalls: msg.ToolCalls, finishReason: raw.Choices[0].FinishReason}, nil
}

// streamChunk is one OpenAI chat.completion.chunk.
type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// maxStreamLine bounds one SSE line from the gateway.
const maxStreamLine = 1 << 20

// readCompletionStream parses an OpenAI-style SSE body. The stream must end
// with [DONE] or a finish_reason; a body cut off before that is an error so
// a truncated answer is never passed off as complete.
func readCompletionStream(ctx context.Context, body io.Reader, onDelta DeltaFunc) (*Response, error) {
	var text strings.Builder
	calls := toolCallParts{}
	finished := false

	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64<<10), maxStreamLine)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue // blank separators, comments, event:/id: fields
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			finished = true
			break
		}
		if data == "" {
			continue
		}
		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil, fmt.Errorf("decode stream chunk: %w", err)
		}
		if chunk.Error != nil {
			return nil, fmt.Errorf("omni stream error: %s", chunk.Error.Message)
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" {
				text.WriteString(ch.Delta.Content)
				if onDelta != nil {
					if err := onDelta(ch.Delta.Content); err != nil {
						return nil, err
					}
				}
			}
			for _, d := range ch.Delta.ToolCalls {
				calls.add(d.Index, d.ID, d.Type, d.Function.Name, d.Function.Arguments)
			}
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				finished = true
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read stream: %w", err)
	}
	if !finished {
		return nil, fmt.Errorf("stream ended before the reply was complete")
	}

	return &Response{Content: text.String(), ToolCalls: calls.list()}, nil
}

// toolCallParts assembles streamed tool-call fragments by index. The first
// fragment for an index opens the call; later ones add to its arguments.
type toolCallParts map[int]*ToolCall

func (p toolCallParts) add(index int, id, typ, name, arguments string) {
	tc := p[index]
	if tc == nil {
		tc = &ToolCall{Type: "function"}
		p[index] = tc
	}
	if id != "" {
		tc.ID = id
	}
	if typ != "" {
		tc.Type = typ
	}
	if name != "" && tc.Function.Name == "" {
		tc.Function.Name = name
	}
	tc.Function.Arguments += arguments
}

// list returns the calls in index order, or nil when there are none.
func (p toolCallParts) list() []ToolCall {
	if len(p) == 0 {
		return nil
	}
	indexes := make([]int, 0, len(p))
	for i := range p {
		indexes = append(indexes, i)
	}
	sort.Ints(indexes)
	out := make([]ToolCall, 0, len(indexes))
	for _, i := range indexes {
		out = append(out, *p[i])
	}
	return out
}
