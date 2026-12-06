package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TaskSession belongs to one chat request. Its credential never enters model messages.
type TaskSession struct {
	client *mcp.ClientSession
	tools  []ToolDef
}

func OpenTaskSession(ctx context.Context, port, tenantID, token string) (*TaskSession, error) {
	entry, err := filepath.Abs("mcp-server/src/chat.ts")
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "bun", "run", entry)
	cmd.Env = []string{"LINCHPIN_CHAT_PORT=" + port, "LINCHPIN_CHAT_TENANT=" + tenantID, "LINCHPIN_CHAT_TOKEN=" + token}
	client := mcp.NewClient(&mcp.Implementation{Name: "linchpin-chat", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, err
	}
	s := &TaskSession{client: cs}
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			_ = cs.Close()
			return nil, err
		}
		params, ok := tool.InputSchema.(map[string]any)
		if !ok {
			_ = cs.Close()
			return nil, fmt.Errorf("invalid input schema for %s", tool.Name)
		}
		s.tools = append(s.tools, ToolDef{Type: "function", Function: FunctionSpec{Name: tool.Name, Description: tool.Description, Parameters: params}})
	}
	return s, nil
}

func (s *TaskSession) hasTool(name string) bool {
	if s != nil {
		for _, tool := range s.tools {
			if tool.Function.Name == name {
				return true
			}
		}
	}
	return false
}

func (s *TaskSession) Close() error { return s.client.Close() }

func (s *TaskSession) call(ctx context.Context, tc ToolCall) (string, error) {
	r, err := s.client.CallTool(ctx, &mcp.CallToolParams{Name: tc.Function.Name, Arguments: json.RawMessage(tc.Function.Arguments)})
	if err != nil {
		return "", err
	}
	if len(r.Content) != 1 {
		return "", errors.New("unexpected task tool response")
	}
	text, ok := r.Content[0].(*mcp.TextContent)
	if !ok {
		return "", errors.New("unexpected task tool content")
	}
	if r.IsError {
		return "", errors.New(text.Text)
	}
	return text.Text, nil
}
