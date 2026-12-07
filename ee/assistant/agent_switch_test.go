package assistant

import (
	"errors"
	"strings"
	"testing"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

func TestDisabledAgentRefusedBeforeModelOrHistory(t *testing.T) {
	for _, body := range []string{
		`{"message":"x"}`,
		`{"message":"x","agent":"feedback"}`,
		`{"message":"x","agent":"feedback","send_feedback":true}`,
		`{"message":"x","conversation_id":"` + convID + `","save_conversation":true}`,
	} {
		for _, sse := range []bool{false, true} {
			f := &fakeAI{disabled: map[string]bool{matterAgent: true, feedbackAgent: true}}
			w := do(mount(t, f), "POST", "/chat", body, sse)
			if w.Code != 403 || !strings.Contains(w.Body.String(), "This agent is unavailable in this workspace") {
				t.Fatalf("%s: %d %s", body, w.Code, w.Body)
			}
			if len(f.sent) != 0 || f.checked != "" || f.appended != nil {
				t.Fatalf("%s: model or history reached", body)
			}
		}
	}
}

func TestOnlyRequestedAgentIsChecked(t *testing.T) {
	f := &fakeAI{disabled: map[string]bool{feedbackAgent: true}}
	if w := do(mount(t, f), "POST", "/chat", `{"message":"x"}`, false); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(f.agentCalls) != 1 || f.agentCalls[0] != matterAgent {
		t.Fatalf("checked %v", f.agentCalls)
	}
}

func TestAgentSwitchErrorsMapLikeHostErrors(t *testing.T) {
	for err, code := range map[error]int{
		moduleapi.ErrWorkspaceRequired: 403,
		moduleapi.ErrInvalid:           400,
		errors.New("db: secret"):       503,
	} {
		f := &fakeAI{agentErr: err}
		w := do(mount(t, f), "POST", "/chat", `{"message":"x"}`, false)
		if w.Code != code || strings.Contains(w.Body.String(), "secret") || len(f.sent) != 0 {
			t.Fatalf("%v: %d %s", err, w.Code, w.Body)
		}
	}
}

func TestDraftsIgnoreAgentSwitches(t *testing.T) {
	// Core never gated ADR-010 drafts on chat_agents.
	f := &fakeAI{disabled: map[string]bool{matterAgent: true, feedbackAgent: true}}
	if _, err := generateDraft(t.Context(), f, moduleapi.DraftInput{Task: "t"}); err != nil || len(f.agentCalls) != 0 {
		t.Fatalf("%v %v", err, f.agentCalls)
	}
}
