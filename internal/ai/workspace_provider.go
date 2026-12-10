package ai

import (
	"context"
	"time"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// WorkspaceProvider is one workspace AI provider entry plus the installation
// settings that govern calls to it.
type WorkspaceProvider struct {
	BaseURL, APIKey, Model string
	// TrustedEndpoint is the one endpoint the operator allows on a private network (AI_TRUSTED_PROVIDER_URL).
	TrustedEndpoint string
	// AppURL is the installation's public address. OpenRouter receives it as the HTTP referer.
	AppURL string
}

// WorkspaceChat is a chat client for a workspace provider that can also list its models.
type WorkspaceChat interface {
	StreamChatter
	Models(ctx context.Context) ([]string, error)
}

// Completer runs one non-streaming completion with multipart user content.
type Completer interface {
	Complete(ctx context.Context, system string, parts []moduleapi.ContentPart) (string, error)
}

// NewWorkspaceChat returns the chat client for a provider entry: the OpenRouter
// SDK client when the base URL is OpenRouter's, otherwise the stdlib client.
func NewWorkspaceChat(p WorkspaceProvider) (WorkspaceChat, error) {
	if IsOpenRouter(p.BaseURL) {
		c, err := newOpenRouter(p, 60*time.Second, 0)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
	c, err := NewWorkspaceClient(p.BaseURL, p.APIKey, p.Model, p.TrustedEndpoint)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// NewWorkspaceCompleterFor returns the module drafting completer for a provider
// entry, choosing OpenRouter the same way as NewWorkspaceChat. A missing model
// or a disallowed endpoint returns moduleapi.ErrProviderUnavailable.
func NewWorkspaceCompleterFor(p WorkspaceProvider) (Completer, error) {
	if !IsOpenRouter(p.BaseURL) {
		c, err := NewWorkspaceCompleter(p.BaseURL, p.APIKey, p.Model, p.TrustedEndpoint)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
	if p.Model == "" {
		return nil, moduleapi.ErrProviderUnavailable
	}
	c, err := newOpenRouter(p, 90*time.Second, maxCompletionReply)
	if err != nil {
		return nil, moduleapi.ErrProviderUnavailable
	}
	return c, nil
}
