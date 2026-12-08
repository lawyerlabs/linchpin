package assistant

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

const privateInvoiceArgs = `{"invoice_id":"49dbeec6-fc60-4980-a390-ea759629a2e8"}`
const privateFinanceRequest = `{"agent":"matter","finance_context":true,"message":"Review my invoice 49dbeec6-fc60-4980-a390-ea759629a2e8","save_conversation":true}`

func financeToolResponse(name, args string) *moduleapi.ModelResponse {
	return &moduleapi.ModelResponse{Content: "Intermediate message", ToolCalls: []moduleapi.ToolCall{
		{ID: "c1", Function: moduleapi.ToolCallFunction{Name: name, Arguments: args}},
	}}
}

func TestFinanceAssistantConsentAndHistory(t *testing.T) {
	f := &fakeAI{financeErr: moduleapi.ErrFinanceSharingOff}
	router := mount(t, f)
	w := do(router, "POST", "/chat", privateFinanceRequest, true)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Empty(t, f.sent)
	require.Zero(t, f.invoiceCalls)

	f.financeErr = nil
	w = do(router, "POST", "/chat", `{"agent":"matter","finance_context":true,"message":"x","history":[{"role":"assistant","content":"finance secret"}]}`, false)
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Empty(t, f.sent)

	w = do(router, "POST", "/chat", `{"agent":"matter","message":"ordinary turn"}`, false)
	require.Equal(t, http.StatusOK, w.Code)
	for _, tool := range f.sentTools[0] {
		require.NotEqual(t, "get_invoice", tool.Function.Name)
		require.NotEqual(t, "propose_journal_entry", tool.Function.Name)
	}
}

func TestFinanceAssistantOnlySendsAllowlistedInvoiceAndNeverSaves(t *testing.T) {
	f := &fakeAI{
		invoice: json.RawMessage(`{"invoice_number":"INV-2","currency":"CAD","status":"issued","due_date":"2026-12-31","total":"120"}`),
		replies: []*moduleapi.ModelResponse{financeToolResponse("get_invoice", privateInvoiceArgs), {Content: "Finance summary"}},
	}
	w := do(mount(t, f), "POST", "/chat", privateFinanceRequest, true)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	require.NotContains(t, w.Body.String(), "event: delta")
	require.NotContains(t, w.Body.String(), "Intermediate")
	require.Contains(t, w.Body.String(), "Finance summary")
	require.Empty(t, f.appended)
	require.Empty(t, f.checked)
	require.Len(t, f.sent, 2)
	require.Len(t, f.sent[0], 2)
	last := f.sent[1][len(f.sent[1])-1]
	require.Equal(t, "tool", last.Role)
	require.JSONEq(t, `{"invoice_number":"INV-2","currency":"CAD","status":"issued","due_date":"2026-12-31","total":"120"}`, last.Content)
}

func TestFinanceAssistantMissingOrHiddenIsIndistinguishable(t *testing.T) {
	for _, invoiceErr := range []error{moduleapi.ErrNotFound, errors.New("database contains a hidden matter")} {
		f := &fakeAI{invoiceErr: invoiceErr, replies: []*moduleapi.ModelResponse{financeToolResponse("get_invoice", privateInvoiceArgs), {Content: "Unavailable"}}}
		w := do(mount(t, f), "POST", "/chat", privateFinanceRequest, false)
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "invoice not found", f.sent[1][len(f.sent[1])-1].Content)
	}
}

func TestFinanceAssistantRevocationSuppressesReplyAndFutureProviderCalls(t *testing.T) {
	for _, field := range []string{"firm approval", "matter visibility"} {
		t.Run(field, func(t *testing.T) {
			f := &fakeAI{invoice: json.RawMessage(`{"invoice_number":"private invoice"}`), replies: []*moduleapi.ModelResponse{
				financeToolResponse("get_invoice", privateInvoiceArgs),
				{Content: "Private invoice summary"},
			}}
			f.onModelCall = func() {
				if len(f.sent) == 2 {
					if field == "firm approval" {
						f.financeErr = moduleapi.ErrFinanceSharingOff
					} else {
						f.invoiceErr = moduleapi.ErrNotFound
					}
				}
			}
			w := do(mount(t, f), "POST", "/chat", privateFinanceRequest, true)
			require.GreaterOrEqual(t, w.Code, 400)
			require.NotContains(t, w.Body.String(), "Private invoice summary")
			require.Empty(t, f.appended)
			require.Len(t, f.sent, 2)
		})
	}

	f := &fakeAI{replies: []*moduleapi.ModelResponse{financeToolResponse("get_invoice", privateInvoiceArgs)}}
	f.onModelCall = func() { f.financeErr = moduleapi.ErrFinanceSharingOff }
	w := do(mount(t, f), "POST", "/chat", privateFinanceRequest, false)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Zero(t, f.invoiceCalls)
	require.Len(t, f.sent, 1)
}

func TestFinanceAssistantReturnsAnEditableProposal(t *testing.T) {
	args := `{"entry_date":"2026-12-01","description":"Rent","reference":"R1","lines":[{"account_code":"1000","debit":"12.50","credit":"0"},{"account_code":"2000","debit":"0","credit":"12.50"}],"source_type":"INVOICE"}`
	f := &fakeAI{replies: []*moduleapi.ModelResponse{financeToolResponse("propose_journal_entry", args)}}
	w := do(mount(t, f), "POST", "/chat", privateFinanceRequest, false)
	require.Equal(t, http.StatusOK, w.Code)
	var reply chatReply
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &reply))
	require.NotNil(t, reply.JournalProposal)
	require.Equal(t, "12.50", reply.JournalProposal.Lines[0].Debit)
	require.NotContains(t, w.Body.String(), "source_type")
	require.Empty(t, f.appended)
	require.Len(t, f.sent, 1)
	_, ok := parseJournalProposal(strings.Replace(args, "12.50", "12e2", 1))
	require.False(t, ok)
}

func TestFinanceAssistantRefusesInvoiceNotNamedByUser(t *testing.T) {
	f := &fakeAI{replies: []*moduleapi.ModelResponse{financeToolResponse("get_invoice", privateInvoiceArgs), {Content: "Please provide the invoice ID."}}}
	w := do(mount(t, f), "POST", "/chat", `{"agent":"matter","finance_context":true,"message":"Look up an invoice"}`, false)
	require.Equal(t, http.StatusOK, w.Code)
	require.Zero(t, f.invoiceCalls)
	require.Equal(t, "invoice not found", f.sent[1][len(f.sent[1])-1].Content)
}
