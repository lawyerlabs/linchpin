package finance

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
)

func listJournalEntries(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	limit, err := parseLimit(r)
	if err != nil {
		return 0, nil, err
	}
	entries, err := c.svc.ListJournalEntries(r.Context(), c.schema, c.tenantID, c.userID, limit)
	return http.StatusOK, entries, err
}

func getJournalEntry(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "entryID")
	if err != nil {
		return 0, nil, err
	}
	entry, err := c.svc.GetJournalEntry(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, entry, err
}

// The bodies below shadow the domain's time.Time date fields with YYYY-MM-DD strings, the format
// the UI sends. Encoding/json prefers the shallower field, so the string wins.

func createJournalEntry(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		accounting.CreateJournalEntryRequest
		EntryDate string `json:"entry_date"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	date, err := parseDate("entry_date", body.EntryDate)
	if err != nil {
		return 0, nil, err
	}
	req := body.CreateJournalEntryRequest
	if accounting.DocumentOwned(req.SourceType) {
		return 0, nil, badRequest("source_type " + req.SourceType + " is reserved for document postings")
	}
	req.UserID = c.userID
	req.EntryDate = time.Now()
	if date != nil {
		req.EntryDate = *date
	}
	if len(req.Lines) < 2 {
		return 0, nil, badRequest("At least 2 lines required")
	}
	entry, err := c.svc.CreateJournalEntry(r.Context(), c.schema, c.tenantID, &req)
	return http.StatusCreated, entry, err
}

// postJournalEntry relies on the domain for the period lock and evidence checks; both fail closed
// as 409 through mapError.
func postJournalEntry(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "entryID")
	if err != nil {
		return 0, nil, err
	}
	var req accounting.PostJournalEntryRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	if strings.TrimSpace(req.Reason) == "" {
		return 0, nil, badRequest("Post reason is required")
	}
	if err := refuseInvoiceEntry(c, r, id); err != nil {
		return 0, nil, err
	}
	if err := c.svc.PostJournalEntry(r.Context(), c.schema, c.tenantID, id, c.userID, req.Reason); err != nil {
		return 0, nil, err
	}
	entry, err := c.svc.GetJournalEntry(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, entry, err
}

func voidJournalEntry(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "entryID")
	if err != nil {
		return 0, nil, err
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	if strings.TrimSpace(req.Reason) == "" {
		return 0, nil, badRequest("Void reason is required")
	}
	if err := refuseInvoiceEntry(c, r, id); err != nil {
		return 0, nil, err
	}
	reversal, err := c.svc.VoidJournalEntry(r.Context(), c.schema, c.tenantID, id, c.userID, req.Reason)
	return http.StatusOK, reversal, err
}

func listTemplates(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	templates, err := c.svc.ListJournalEntryTemplates(r.Context(), c.schema, c.tenantID, activeOnly(r))
	return http.StatusOK, templates, err
}

func getTemplate(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "templateID")
	if err != nil {
		return 0, nil, err
	}
	template, err := c.svc.GetJournalEntryTemplate(r.Context(), c.schema, c.tenantID, id)
	return http.StatusOK, template, err
}

func createTemplate(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		accounting.CreateJournalEntryTemplateRequest
		StartDate          string `json:"start_date,omitempty"`
		EndDate            string `json:"end_date,omitempty"`
		NextGenerationDate string `json:"next_generation_date,omitempty"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.CreateJournalEntryTemplateRequest
	req.UserID = c.userID
	var err error
	if req.StartDate, err = parseDate("start_date", body.StartDate); err != nil {
		return 0, nil, err
	}
	if req.EndDate, err = parseDate("end_date", body.EndDate); err != nil {
		return 0, nil, err
	}
	if req.NextGenerationDate, err = parseDate("next_generation_date", body.NextGenerationDate); err != nil {
		return 0, nil, err
	}
	template, err := c.svc.CreateJournalEntryTemplate(r.Context(), c.schema, c.tenantID, &req)
	return http.StatusCreated, template, err
}

// requirePostApproval demands approve_entries when a template request also posts its entry.
// Creating drafts from a template needs only the route's create_entries.
func (c *call) requirePostApproval(r *http.Request, post bool) error {
	if !post {
		return nil
	}
	return c.svc.RequireApprovePermission(r.Context(), c.schema, c.tenantID, c.userID)
}

func applyTemplate(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "templateID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		accounting.ApplyJournalEntryTemplateRequest
		EntryDate string `json:"entry_date"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	date, err := parseDate("entry_date", body.EntryDate)
	if err != nil {
		return 0, nil, err
	}
	req := body.ApplyJournalEntryTemplateRequest
	req.UserID = c.userID
	if err := c.requirePostApproval(r, req.Post); err != nil {
		return 0, nil, err
	}
	req.EntryDate = time.Now()
	if date != nil {
		req.EntryDate = *date
	}
	entry, err := c.svc.ApplyJournalEntryTemplate(r.Context(), c.schema, c.tenantID, id, &req)
	return http.StatusCreated, entry, err
}

func generateTemplate(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "templateID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		accounting.GenerateJournalEntryTemplateRequest
		EntryDate string `json:"entry_date,omitempty"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.GenerateJournalEntryTemplateRequest
	req.UserID = c.userID
	if err := c.requirePostApproval(r, req.Post); err != nil {
		return 0, nil, err
	}
	if req.EntryDate, err = parseDate("entry_date", body.EntryDate); err != nil {
		return 0, nil, err
	}
	result, err := c.svc.GenerateJournalEntryTemplate(r.Context(), c.schema, c.tenantID, id, &req)
	return http.StatusOK, result, err
}

func generateDueTemplates(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		accounting.GenerateDueJournalEntryTemplatesRequest
		AsOfDate string `json:"as_of_date,omitempty"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.GenerateDueJournalEntryTemplatesRequest
	req.UserID = c.userID
	if err := c.requirePostApproval(r, req.Post); err != nil {
		return 0, nil, err
	}
	var err error
	if req.AsOfDate, err = parseDate("as_of_date", body.AsOfDate); err != nil {
		return 0, nil, err
	}
	results, err := c.svc.GenerateDueJournalEntryTemplates(r.Context(), c.schema, c.tenantID, &req)
	return http.StatusOK, results, err
}

func trialBalance(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	asOf, err := parseAsOfDate(r)
	if err != nil {
		return 0, nil, err
	}
	tb, err := c.svc.GetTrialBalance(r.Context(), c.schema, c.tenantID, c.userID, asOf)
	return reportResponse(c, r, "trial-balance", asOf.Format(time.DateOnly), tb, err)
}

func accountBalance(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	asOf, err := parseAsOfDate(r)
	if err != nil {
		return 0, nil, err
	}
	balance, err := c.svc.GetAccountBalance(r.Context(), c.schema, c.tenantID, c.userID, id, asOf)
	return http.StatusOK, map[string]any{"account_id": id, "as_of_date": asOf.Format("2006-01-02"), "balance": balance}, err
}

// refuseInvoiceEntry keeps invoice and payment postings in step with their document: only the
// document's routes may post or void them.
func refuseInvoiceEntry(c *call, r *http.Request, id string) error {
	entry, err := c.svc.GetJournalEntry(r.Context(), c.schema, c.tenantID, c.userID, id)
	if err != nil {
		return err
	}
	if accounting.DocumentOwned(entry.SourceType) {
		return fmt.Errorf("%w: this entry belongs to a document (invoice, payment, bank transaction, expense or asset); void or reverse that instead", accounting.ErrStateConflict)
	}
	return nil
}
