package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/feedback"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

type captureFeedback struct {
	reports []feedback.Report
}

func (*captureFeedback) Recipient() string { return "private@example.test" }

func (c *captureFeedback) Send(_ context.Context, report feedback.Report) error {
	c.reports = append(c.reports, report)
	return nil
}

func TestProductFeedbackRequiresSignedInUserAndSharesApprovedFields(t *testing.T) {
	capture := &captureFeedback{}
	h := &Handlers{feedbackDelivery: capture}
	chat := &ai.ChatRequest{
		TenantID: "workspace", Message: "Edited report", FeedbackID: "retry-id", FeedbackPage: "Settings",
		History: []ai.Message{{Role: "user", Content: "sensitive earlier conversation"}},
	}
	for _, kind := range []string{auth.TokenKindAPIToken, auth.TokenKindAccessToken} {
		req := httptest.NewRequest(http.MethodPost, "/ai/chat", nil)
		req.Header.Set("Accept", "text/event-stream")
		req = req.WithContext(context.WithValue(req.Context(), auth.ClaimsContextKey, &auth.Claims{
			UserID: "signed-in", TokenKind: kind, Email: "person@example.test",
		}))
		rec := httptest.NewRecorder()
		h.productFeedback(rec, req, chat)
		if kind == auth.TokenKindAPIToken {
			require.Equal(t, http.StatusForbidden, rec.Code)
			require.Empty(t, capture.reports)
			continue
		}
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Body.String(), "event: done")
		require.Equal(t, []feedback.Report{{
			ID: "retry-id", TenantID: "workspace", UserID: "signed-in", Text: "Edited report", Page: "Settings",
		}}, capture.reports)

		chat.FeedbackReply = true
		h.productFeedback(httptest.NewRecorder(), req, chat)
		require.Equal(t, "person@example.test", capture.reports[1].ReplyTo)
	}
}

func TestAIChatOnlyDeliversExplicitFeedback(t *testing.T) {
	capture := &captureFeedback{}
	model := &scriptedStreamer{turns: []streamTurn{{deltas: []string{"DRAFT\nA button is clipped."}}}}
	repo := newMockTenantRepository()
	repo.addTestTenant("workspace", "Workspace", "workspace")
	h := &Handlers{aiAgent: ai.NewAgent(model, ai.Services{}), chatLLM: fixedChatLLM(model), tenantService: newTestTenantService(repo), feedbackDelivery: capture}

	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/ai/chat", strings.NewReader(body))
		r = withURLParams(r, map[string]string{"tenantID": "workspace"})
		r = r.WithContext(context.WithValue(r.Context(), auth.ClaimsContextKey, &auth.Claims{
			UserID: "signed-in", TenantID: "workspace", Role: tenant.RoleViewer,
			TokenKind: auth.TokenKindAccessToken, Email: "person@example.test",
		}))
		w := httptest.NewRecorder()
		h.AIChat(w, r)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return w
	}

	w := post(`{"agent":"feedback","message":"The settings button is clipped."}`)
	var preview ai.ChatReply
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &preview))
	require.Equal(t, "A button is clipped.", preview.FeedbackPreview)
	require.NotEmpty(t, preview.FeedbackID)
	require.Equal(t, "person@example.test", preview.FeedbackReplyAddress)
	require.Empty(t, capture.reports)

	post(fmt.Sprintf(`{"agent":"feedback","message":"Edited feedback.","send_feedback":true,"feedback_id":%q}`, preview.FeedbackID))
	require.Equal(t, 1, model.calls)
	require.Equal(t, []feedback.Report{{
		ID: preview.FeedbackID, TenantID: "workspace", UserID: "signed-in", Text: "Edited feedback.",
	}}, capture.reports)
}
