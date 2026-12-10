package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	openrouter "github.com/OpenRouterTeam/go-sdk"
	"github.com/OpenRouterTeam/go-sdk/models/components"
	"github.com/OpenRouterTeam/go-sdk/models/operations"
	"github.com/OpenRouterTeam/go-sdk/models/sdkerrors"
	"github.com/OpenRouterTeam/go-sdk/optionalnullable"
	"github.com/OpenRouterTeam/go-sdk/retry"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// The OpenRouter SDK's types stay in this file. The rest of Linchpin sees only
// the WorkspaceChat and Completer interfaces and this package's own types.

// ErrNoPrivateProvider means OpenRouter found no provider for the model that
// meets Linchpin's privacy routing. Its message is safe to show the user. It
// also matches ErrProviderCall, so module drafts treat it as a failed call.
var ErrNoPrivateProvider error = noPrivateProviderError{}

type noPrivateProviderError struct{}

func (noPrivateProviderError) Error() string {
	return "No provider for this model meets the privacy settings; choose another model"
}

func (noPrivateProviderError) Is(target error) bool { return target == ErrProviderCall }

const (
	openRouterHost  = "openrouter.ai"
	openRouterTitle = "Linchpin"
	// openRouterReferer is the same for every install. OpenRouter groups apps
	// by referer in its public rankings, so an install's own address must
	// never be sent: it would publish the firm's hostname.
	openRouterReferer = "https://github.com/lawyerlabs/linchpin"
)

// IsOpenRouter reports whether a provider base URL is OpenRouter's API: https
// on the host openrouter.ai exactly. The provider entry's ID does not matter.
func IsOpenRouter(baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	return err == nil && u.Scheme == "https" && strings.EqualFold(u.Host, openRouterHost)
}

// openRouterClient calls OpenRouter through its Go SDK with privacy routing on.
type openRouterClient struct {
	sdk     *openrouter.OpenRouter
	model   string
	headers map[string]string
}

// newOpenRouter builds the SDK client on the guarded provider HTTP client, so
// the destination checks of every workspace provider still apply. Every
// setting is passed explicitly: the SDK reads OPENROUTER_API_KEY,
// OPENROUTER_HTTP_REFERER and OPENROUTER_X_TITLE only for options left unset.
// maxBody, when positive, bounds each response body.
func newOpenRouter(p WorkspaceProvider, timeout time.Duration, maxBody int64) (*openRouterClient, error) {
	httpClient, base, err := newProviderHTTPClient(p.BaseURL, p.APIKey, p.Model, p.TrustedEndpoint, timeout)
	if err != nil {
		return nil, err
	}
	var client openrouter.HTTPClient = httpClient
	if maxBody > 0 {
		client = cappedBodyClient{httpClient, maxBody}
	}
	sdk := openrouter.New(
		openrouter.WithClient(client),
		openrouter.WithServerURL(base+"/v1"),
		openrouter.WithSecurity(p.APIKey),
		openrouter.WithHTTPReferer(openRouterReferer),
		openrouter.WithXTitle(openRouterTitle),
		// A retry could repeat a half-streamed reply or a turn that called tools.
		openrouter.WithRetryConfig(retry.Config{Strategy: "none"}),
	)
	// The SDK sends its referer and title globals only on some operations, so
	// every call also sets them as headers.
	return &openRouterClient{sdk: sdk, model: p.Model, headers: map[string]string{
		"HTTP-Referer": openRouterReferer,
		"X-Title":      openRouterTitle,
	}}, nil
}

// privacyRouting asks OpenRouter to use only providers that neither collect
// nor retain prompts. It is on for every OpenRouter request.
func privacyRouting() optionalnullable.OptionalNullable[components.ProviderPreferences] {
	deny := components.DataCollectionDeny
	zdr := true
	return optionalnullable.From(&components.ProviderPreferences{
		DataCollection: optionalnullable.From(&deny),
		Zdr:            optionalnullable.From(&zdr),
	})
}

func (o *openRouterClient) request(messages []components.ChatMessages, tools []ToolDef, model string, stream bool) components.ChatRequest {
	m := o.model
	if model != "" {
		m = model
	}
	req := components.ChatRequest{
		Model:    &m,
		Messages: messages,
		Provider: privacyRouting(),
		Stream:   &stream,
	}
	for _, t := range tools {
		fn := components.ChatFunctionToolFunctionFunction{Name: t.Function.Name, Parameters: t.Function.Parameters}
		if t.Function.Description != "" {
			fn.Description = &t.Function.Description
		}
		req.Tools = append(req.Tools, components.CreateChatFunctionToolChatFunctionToolFunction(
			components.ChatFunctionToolFunction{Type: components.ChatFunctionToolTypeFunction, Function: fn}))
	}
	if len(tools) > 0 {
		choice := components.CreateChatToolChoiceChatToolChoiceAuto(components.ChatToolChoiceAutoAuto)
		req.ToolChoice = &choice
	}
	return req
}

func (o *openRouterClient) send(ctx context.Context, req components.ChatRequest) (*operations.SendChatCompletionRequestResponse, error) {
	opts := []operations.Option{operations.WithSetHeaders(o.headers)}
	if req.Stream != nil && *req.Stream {
		opts = append(opts, operations.WithAcceptHeaderOverride(operations.AcceptHeaderEnumTextEventStream))
	}
	res, err := o.sdk.Chat.Send(ctx, req, nil, opts...)
	if err != nil {
		if isPrivacyRefusal(err) {
			return nil, ErrNoPrivateProvider
		}
		return nil, fmt.Errorf("openrouter request: %w", err)
	}
	return res, nil
}

// Chat sends a chat completion. model overrides the configured model when non-empty.
func (o *openRouterClient) Chat(ctx context.Context, messages []Message, tools []ToolDef, model string) (*Response, error) {
	return o.chat(ctx, messages, tools, model, false, nil)
}

// ChatStream streams a chat completion, passing each text fragment to onDelta.
// Like Client.ChatStream, the reply must finish ([DONE] or a finish_reason),
// and a provider that answers with plain JSON has its text passed once.
func (o *openRouterClient) ChatStream(ctx context.Context, messages []Message, tools []ToolDef, model string, onDelta DeltaFunc) (*Response, error) {
	return o.chat(ctx, messages, tools, model, true, onDelta)
}

func (o *openRouterClient) chat(ctx context.Context, messages []Message, tools []ToolDef, model string, stream bool, onDelta DeltaFunc) (*Response, error) {
	msgs, err := openRouterMessages(messages)
	if err != nil {
		return nil, err
	}
	res, err := o.send(ctx, o.request(msgs, tools, model, stream))
	if err != nil {
		return nil, err
	}
	if res.EventStream != nil {
		return readOpenRouterStream(ctx, res.EventStream, onDelta)
	}
	if res.ChatResult == nil {
		return nil, fmt.Errorf("openrouter: empty response")
	}
	out, err := openRouterResult(res.ChatResult)
	if err != nil {
		return nil, err
	}
	if stream && out.Content != "" && len(out.ToolCalls) == 0 && onDelta != nil {
		if err := onDelta(out.Content); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func openRouterMessages(messages []Message) ([]components.ChatMessages, error) {
	out := make([]components.ChatMessages, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case "system":
			out = append(out, components.CreateChatMessagesSystem(components.ChatSystemMessage{
				Role: components.ChatSystemMessageRoleSystem, Content: components.CreateChatSystemMessageContentStr(m.Content)}))
		case "user":
			out = append(out, components.CreateChatMessagesUser(components.ChatUserMessage{
				Role: components.ChatUserMessageRoleUser, Content: components.CreateChatUserMessageContentStr(m.Content)}))
		case "assistant":
			msg := components.ChatAssistantMessage{Role: components.ChatAssistantMessageRoleAssistant}
			if m.Content != "" || len(m.ToolCalls) == 0 {
				content := components.CreateChatAssistantMessageContentStr(m.Content)
				msg.Content = optionalnullable.From(&content)
			}
			for _, tc := range m.ToolCalls {
				msg.ToolCalls = append(msg.ToolCalls, components.ChatToolCall{
					ID: tc.ID, Type: components.ChatToolCallTypeFunction,
					Function: components.ChatToolCallFunction{Name: tc.Function.Name, Arguments: tc.Function.Arguments},
				})
			}
			out = append(out, components.CreateChatMessagesAssistant(msg))
		case "tool":
			out = append(out, components.CreateChatMessagesTool(components.ChatToolMessage{
				Role: components.ChatToolMessageRoleTool, ToolCallID: m.ToolCallID,
				Content: components.CreateChatToolMessageContentStr(m.Content)}))
		default:
			return nil, fmt.Errorf("openrouter: unsupported message role %q", m.Role)
		}
	}
	return out, nil
}

func openRouterResult(r *components.ChatResult) (*Response, error) {
	if len(r.Choices) == 0 {
		return nil, fmt.Errorf("empty choices in response")
	}
	choice := r.Choices[0]
	out := &Response{}
	if choice.FinishReason != nil {
		out.finishReason = string(*choice.FinishReason)
	}
	if content, ok := choice.Message.Content.Get(); ok && content != nil {
		if content.Str != nil {
			out.Content = *content.Str
		}
		for _, item := range content.ArrayOfChatContentItems {
			if item.ChatContentText != nil {
				out.Content += item.ChatContentText.Text
			}
		}
	}
	for _, tc := range choice.Message.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, ToolCall{ID: tc.ID, Type: string(tc.Type),
			Function: FunctionCall{Name: tc.Function.Name, Arguments: tc.Function.Arguments}})
	}
	return out, nil
}

// readOpenRouterStream applies readCompletionStream's rules to the SDK's event
// stream: tool-call fragments are assembled by index, and a stream that ends
// without [DONE] or a finish_reason is an error.
func readOpenRouterStream(ctx context.Context, es interface {
	Next() bool
	Value() *components.ChatStreamingResponse
	Err() error
	Close() error
}, onDelta DeltaFunc) (*Response, error) {
	defer func() { _ = es.Close() }()
	var text strings.Builder
	calls := toolCallParts{}
	finished := false
	for es.Next() {
		chunk := es.Value().Data
		if chunk.Error != nil {
			return nil, fmt.Errorf("openrouter stream error: %s", chunk.Error.Message)
		}
		for _, ch := range chunk.Choices {
			if delta, _ := ch.Delta.Content.GetOrZero(); delta != "" {
				text.WriteString(delta)
				if onDelta != nil {
					if err := onDelta(delta); err != nil {
						return nil, err
					}
				}
			}
			for _, d := range ch.Delta.ToolCalls {
				var id, typ, name, args string
				if d.ID != nil {
					id = *d.ID
				}
				if d.Type != nil {
					typ = string(*d.Type)
				}
				if d.Function != nil {
					if d.Function.Name != nil {
						name = *d.Function.Name
					}
					if d.Function.Arguments != nil {
						args = *d.Function.Arguments
					}
				}
				calls.add(int(d.Index), id, typ, name, args)
			}
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				finished = true
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch err := es.Err(); {
	case err == nil:
		finished = true // the SDK stops cleanly only at [DONE]
	case errors.Is(err, io.ErrUnexpectedEOF):
		// The body ended without [DONE]; a finish_reason still completes the reply.
	default:
		return nil, fmt.Errorf("read stream: %w", err)
	}
	if !finished {
		return nil, fmt.Errorf("stream ended before the reply was complete")
	}
	return &Response{Content: text.String(), ToolCalls: calls.list()}, nil
}

// isPrivacyRefusal reports whether OpenRouter refused the request because no
// provider for the model meets the data policy. OpenRouter answers 404 with a
// message naming the data policy.
func isPrivacyRefusal(err error) bool {
	var message string
	var notFound *sdkerrors.NotFoundResponseError
	var apiErr *sdkerrors.APIError
	switch {
	case errors.As(err, &notFound):
		message = notFound.Error_.Message
	case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound:
		var body struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal([]byte(apiErr.Body), &body)
		message = body.Error.Message
	default:
		return false
	}
	message = strings.ToLower(message)
	return strings.Contains(message, "data policy") || strings.Contains(message, "zero data retention") || strings.Contains(message, "zdr")
}

// Models lists the OpenRouter models that support tool calling, capped at maxModelIDs.
func (o *openRouterClient) Models(ctx context.Context) ([]string, error) {
	tools := string(components.ParameterTools)
	res, err := o.sdk.Models.List(ctx, &operations.GetModelsRequest{SupportedParameters: &tools}, operations.WithSetHeaders(o.headers))
	if err != nil {
		return nil, fmt.Errorf("models request: %w", err)
	}
	ids := make([]string, 0, min(len(res.Result.Data), maxModelIDs))
	for _, m := range res.Result.Data {
		if m.ID == "" || !slices.Contains(m.SupportedParameters, components.ParameterTools) {
			continue
		}
		ids = append(ids, m.ID)
		if len(ids) == maxModelIDs {
			break
		}
	}
	return ids, nil
}

// Complete behaves like WorkspaceCompleter.Complete: system and parts go as one
// user message, and only a finished, plain-text reply is accepted.
func (o *openRouterClient) Complete(ctx context.Context, system string, parts []moduleapi.ContentPart) (string, error) {
	items := make([]components.ChatContentItems, 0, len(parts))
	for _, part := range parts {
		f := part.File
		if f == nil {
			items = append(items, openRouterText(part.Text))
			continue
		}
		mt, _, err := mime.ParseMediaType(f.ContentType)
		if err != nil {
			mt = "application/octet-stream"
		}
		if (strings.HasPrefix(mt, "text/") || mt == "application/json") && utf8.Valid(f.Data) {
			items = append(items, openRouterText(string(f.Data)))
			continue
		}
		dataURL := "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(f.Data)
		if mt == "image/png" || mt == "image/jpeg" || mt == "image/webp" {
			items = append(items, components.CreateChatContentItemsImageURL(components.ChatContentImage{
				Type: components.ChatContentImageTypeImageURL, ImageURL: components.ChatContentImageImageURL{URL: dataURL}}))
		} else {
			name := f.Name
			items = append(items, components.CreateChatContentItemsFile(components.ChatContentFile{
				Type: components.ChatContentFileTypeFile, File: components.ChatContentFileFile{Filename: &name, FileData: &dataURL}}))
		}
	}
	messages := []components.ChatMessages{
		components.CreateChatMessagesSystem(components.ChatSystemMessage{
			Role: components.ChatSystemMessageRoleSystem, Content: components.CreateChatSystemMessageContentStr(system)}),
		components.CreateChatMessagesUser(components.ChatUserMessage{
			Role: components.ChatUserMessageRoleUser, Content: components.CreateChatUserMessageContentArrayOfChatContentItems(items)}),
	}
	res, err := o.send(ctx, o.request(messages, nil, "", false))
	if errors.Is(err, ErrNoPrivateProvider) {
		return "", ErrNoPrivateProvider
	}
	if err != nil || res.ChatResult == nil {
		if res != nil && res.EventStream != nil {
			_ = res.EventStream.Close()
		}
		return "", ErrProviderCall
	}
	reply, err := openRouterResult(res.ChatResult)
	if err != nil || (reply.finishReason != "" && reply.finishReason != "stop") || strings.TrimSpace(reply.Content) == "" || len(reply.Content) > 1<<20 || strings.ContainsRune(reply.Content, 0) || len(reply.ToolCalls) > 0 {
		return "", ErrProviderCall
	}
	return reply.Content, nil
}

func openRouterText(text string) components.ChatContentItems {
	return components.CreateChatContentItemsText(components.ChatContentText{Type: components.ChatContentTextTypeText, Text: text})
}

// cappedBodyClient fails a response whose body is longer than max bytes.
type cappedBodyClient struct {
	client *http.Client
	max    int64
}

func (c cappedBodyClient) Do(req *http.Request) (*http.Response, error) {
	resp, err := c.client.Do(req) //nolint:gosec // G704: c.client is the guarded provider client; its dialer checks every destination.
	if err != nil {
		return nil, err
	}
	resp.Body = &cappedBody{ReadCloser: resp.Body, left: c.max}
	return resp, nil
}

type cappedBody struct {
	io.ReadCloser
	left int64
}

func (b *cappedBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		var one [1]byte
		if n, _ := b.ReadCloser.Read(one[:]); n > 0 {
			return 0, errors.New("provider reply too large")
		}
		return 0, io.EOF
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.ReadCloser.Read(p)
	b.left -= int64(n)
	return n, err
}
