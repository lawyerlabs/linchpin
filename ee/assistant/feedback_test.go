package assistant

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

func TestFeedbackDraft(t *testing.T) {
	f := &fakeAI{replies: []*moduleapi.ModelResponse{{Content: "DRAFT\nExport button does nothing.\n"}}}
	w := do(mount(t, f), "POST", "/chat", `{"message":"export broke","agent":"feedback","page_context":"Matters","history":[{"role":"user","content":"earlier"}]}`, false)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var reply chatReply
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	if reply.FeedbackPreview != "Export button does nothing." || reply.FeedbackID == "" || !strings.HasPrefix(reply.Text, "Review") {
		t.Fatalf("%+v", reply)
	}
	// Only the prompt and the message reach the model: no page, history or tools.
	if sent := f.sent[0]; len(sent) != 2 || sent[0].Content != feedbackPrompt || sent[1].Content != "export broke" {
		t.Fatalf("%+v", sent)
	}
}

func TestFeedbackDraftCRLF(t *testing.T) {
	f := &fakeAI{replies: []*moduleapi.ModelResponse{{Content: "DRAFT\r\nExport fails.\r\nSteps: click.\r\n"}}}
	w := do(mount(t, f), "POST", "/chat", `{"message":"export broke","agent":"feedback"}`, false)
	var reply chatReply
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || reply.FeedbackPreview != "Export fails.\nSteps: click." {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestFeedbackQuestionHasNoPreview(t *testing.T) {
	f := &fakeAI{replies: []*moduleapi.ModelResponse{{Content: "What did you expect?"}}}
	w := do(mount(t, f), "POST", "/chat", `{"message":"broken","agent":"feedback"}`, false)
	if w.Code != 200 || strings.Contains(w.Body.String(), "feedback_preview") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestFeedbackRequestRules(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		code int
	}{
		"send via matter":      {`{"message":"x","send_feedback":true}`, 400},
		"feedback attachments": {`{"message":"x","agent":"feedback","attachments":[{"type":"matter","id":"` + matterID + `"}]}`, 400},
		"send unavailable":     {`{"message":"x","agent":"feedback","send_feedback":true}`, 503},
	} {
		f := &fakeAI{}
		if w := do(mount(t, f), "POST", "/chat", tc.body, false); w.Code != tc.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		if len(f.sent) != 0 {
			t.Errorf("%s: model called", name)
		}
	}
}
