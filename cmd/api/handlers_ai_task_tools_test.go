//go:build chatmcp

package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/stretchr/testify/require"
)

type toolListChatter struct{ names []string }

func (c *toolListChatter) Chat(_ context.Context, _ []ai.Message, tools []ai.ToolDef, _ string) (*ai.Response, error) {
	for _, tool := range tools {
		c.names = append(c.names, tool.Function.Name)
	}
	return &ai.Response{Content: "ok"}, nil
}

func TestMatterAssistantTaskToolsByRole(t *testing.T) {
	t.Chdir("../..")
	for _, tc := range []struct {
		name, role string
		taskWrites bool
	}{
		{"owner", tenant.RoleOwner, true},
		{"viewer", tenant.RoleViewer, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockTenantRepository()
			repo.addTestTenant("t1", "Workspace", "practice")
			model := &toolListChatter{}
			h := &Handlers{aiAgent: ai.NewAgent(model, ai.Services{}), chatLLM: fixedChatLLM(model), tenantService: newTestTenantService(repo), chatTaskPort: "1"}
			r := httptest.NewRequest("POST", "/ai/chat", strings.NewReader(`{"agent":"matter","message":"Which task tools are available?"}`))
			r = withURLParams(r, map[string]string{"tenantID": "t1"})
			r.Header.Set("Authorization", "Bearer synthetic-session")
			ctx := context.WithValue(r.Context(), auth.ClaimsContextKey, &auth.Claims{TenantID: "t1", UserID: "member", TokenKind: auth.TokenKindAccessToken, Role: tc.role})
			r = r.WithContext(ctx)
			rec := httptest.NewRecorder()
			h.AIChat(rec, r)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			require.Contains(t, model.names, "list_matter_tasks")
			for _, name := range []string{"create_task", "update_task", "apply_task_template"} {
				if tc.taskWrites {
					require.Contains(t, model.names, name)
				} else {
					require.NotContains(t, model.names, name)
				}
			}
		})
	}
}
