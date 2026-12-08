//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// recurringDoc mirrors the JSON the API returns for a recurring invoice template.
type recurringDoc struct {
	ID                 string          `json:"id"`
	Name               string          `json:"name"`
	ContactID          string          `json:"contact_id"`
	Frequency          string          `json:"frequency"`
	IsActive           bool            `json:"is_active"`
	NextGenerationDate string          `json:"next_generation_date"`
	Lines              []recurringLine `json:"lines"`
}

type recurringLine struct {
	Description string          `json:"description"`
	Quantity    decimal.Decimal `json:"quantity"`
	UnitPrice   decimal.Decimal `json:"unit_price"`
	TaxRate     decimal.Decimal `json:"tax_rate"`
}

type generationResult struct {
	RecurringInvoiceID     string `json:"recurring_invoice_id"`
	GeneratedInvoiceID     string `json:"generated_invoice_id"`
	GeneratedInvoiceNumber string `json:"generated_invoice_number"`
	Status                 string `json:"status"`
	EmailStatus            string `json:"email_status"`
}

// createRecurringBody builds the minimal JSON for create.
func (e *ledgerEnv) createRecurringBody(contactID, start string) string {
	return fmt.Sprintf(`{
		"name": "Monthly retainer",
		"contact_id": %q,
		"invoice_type": "SALES",
		"frequency": "MONTHLY",
		"start_date": %q,
		"payment_terms_days": 14,
		"lines": [
			{"description": "Retainer fee", "quantity": "1", "unit_price": "1000.00", "tax_code": "HST13"}
		]
	}`, contactID, start)
}

func (e *ledgerEnv) createRecurring(t *testing.T, contactID, start string) recurringDoc {
	t.Helper()
	status, body := e.do(http.MethodPost, "/recurring-invoices", e.createRecurringBody(contactID, start))
	require.Equal(t, http.StatusCreated, status, string(body))
	var ri recurringDoc
	require.NoError(t, json.Unmarshal(body, &ri))
	return ri
}

func (e *ledgerEnv) generateRecurring(t *testing.T, id string, wantStatus int) generationResult {
	t.Helper()
	status, body := e.do(http.MethodPost, "/recurring-invoices/"+id+"/generate", "")
	require.Equal(t, wantStatus, status, string(body))
	var r generationResult
	_ = json.Unmarshal(body, &r)
	return r
}

// TestRecurringHappyPath: create template → generate → verify draft invoice with correct totals and advanced next_date.
func TestRecurringHappyPath(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)

	// Create template with start_date in the past so it's immediately due.
	startDate := "2026-01-01"
	ri := e.createRecurring(t, contactID, startDate)
	require.NotEmpty(t, ri.ID)
	require.Equal(t, "Monthly retainer", ri.Name)
	require.True(t, ri.IsActive)
	require.Equal(t, "2026-01-01", ri.NextGenerationDate[:10])
	require.Len(t, ri.Lines, 0) // list doesn't return lines; use get

	// Get returns lines.
	status, body := e.do(http.MethodGet, "/recurring-invoices/"+ri.ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var riDetail recurringDoc
	require.NoError(t, json.Unmarshal(body, &riDetail))
	require.Len(t, riDetail.Lines, 1)

	// Generate: should produce a DRAFT invoice and advance next_date by one month.
	result := e.generateRecurring(t, ri.ID, http.StatusOK)
	require.Equal(t, "generated", result.Status)
	require.NotEmpty(t, result.GeneratedInvoiceID)
	require.NotEmpty(t, result.GeneratedInvoiceNumber)
	require.Equal(t, "SKIPPED", result.EmailStatus) // email not sent in this release

	// Verify the generated invoice is DRAFT with correct totals (1000 + 13% HST = 1130).
	status, body = e.do(http.MethodGet, "/invoices/"+result.GeneratedInvoiceID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var inv invoiceDoc
	require.NoError(t, json.Unmarshal(body, &inv))
	require.Equal(t, "DRAFT", inv.Status)
	require.True(t, inv.Total.Equal(decimal.RequireFromString("1130")), "total want 1130, got %s", inv.Total)

	// Template next_date must have advanced by one month (Jan 1 → Feb 1).
	status, body = e.do(http.MethodGet, "/recurring-invoices/"+ri.ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var riAfter recurringDoc
	require.NoError(t, json.Unmarshal(body, &riAfter))
	require.Equal(t, "2026-02-01", riAfter.NextGenerationDate[:10], "next_date should advance by one month")
}

// TestRecurringGenerateDue: generate-due only triggers due templates; idempotent on rerun same day.
func TestRecurringGenerateDue(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)

	// Template starting today → due now; its next period is after today.
	riDue := e.createRecurring(t, contactID, time.Now().Format("2006-01-02"))

	// Template with future start_date → not due.
	future := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	riFuture := e.createRecurring(t, contactID, future)

	// generate-due
	status, body := e.do(http.MethodPost, "/recurring-invoices/generate-due", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var results []generationResult
	require.NoError(t, json.Unmarshal(body, &results))

	// Only the due template generated.
	require.Len(t, results, 1)
	require.Equal(t, riDue.ID, results[0].RecurringInvoiceID)
	require.Equal(t, "generated", results[0].Status)

	// Rerun same day: due template advanced past today, so nothing generates again.
	status, body = e.do(http.MethodPost, "/recurring-invoices/generate-due", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var results2 []generationResult
	require.NoError(t, json.Unmarshal(body, &results2))
	require.Empty(t, results2, "rerun should not generate again the same day")

	// Future template stays untouched.
	status, body = e.do(http.MethodGet, "/recurring-invoices/"+riFuture.ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var ri recurringDoc
	require.NoError(t, json.Unmarshal(body, &ri))
	require.Equal(t, future, ri.NextGenerationDate[:10], "future template next_date must not change")
}

// TestRecurringPausePreventsGenerateDue: a paused template is skipped by generate-due.
func TestRecurringPausePreventsGenerateDue(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	ri := e.createRecurring(t, contactID, "2026-01-01")

	// Pause it.
	status, _ := e.do(http.MethodPost, "/recurring-invoices/"+ri.ID+"/pause", "")
	require.Equal(t, http.StatusNoContent, status)

	e.generateRecurring(t, ri.ID, http.StatusConflict)

	// generate-due should skip it.
	status, body := e.do(http.MethodPost, "/recurring-invoices/generate-due", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var results []generationResult
	require.NoError(t, json.Unmarshal(body, &results))
	require.Empty(t, results, "paused template should not be generated")

	// Resume and verify it appears in generate-due.
	status, _ = e.do(http.MethodPost, "/recurring-invoices/"+ri.ID+"/resume", "")
	require.Equal(t, http.StatusNoContent, status)

	status, body = e.do(http.MethodPost, "/recurring-invoices/generate-due", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.NoError(t, json.Unmarshal(body, &results))
	require.Len(t, results, 1)
	require.Equal(t, ri.ID, results[0].RecurringInvoiceID)
}

// TestRecurringFromInvoice: from-invoice copies lines correctly.
func TestRecurringFromInvoice(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)

	// Create a source invoice.
	inv := e.createInvoice(t, "SALES", contactID, "", "500")
	require.Equal(t, "DRAFT", inv.Status)

	// Create recurring from that invoice.
	status, body := e.do(http.MethodPost, "/recurring-invoices/from-invoice/"+inv.ID,
		`{"name":"Weekly from invoice","frequency":"WEEKLY","start_date":"2026-01-01","payment_terms_days":7}`)
	require.Equal(t, http.StatusCreated, status, string(body))
	var ri recurringDoc
	require.NoError(t, json.Unmarshal(body, &ri))
	require.NotEmpty(t, ri.ID)

	// Lines should be copied.
	status, body = e.do(http.MethodGet, "/recurring-invoices/"+ri.ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var riDetail recurringDoc
	require.NoError(t, json.Unmarshal(body, &riDetail))
	require.Len(t, riDetail.Lines, 1, "should have one line copied from invoice")
}

// TestRecurringValidation: missing name, missing contact, empty lines → 400.
func TestRecurringValidation(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)

	cases := []struct {
		name string
		body string
	}{
		{"missing name", fmt.Sprintf(`{"contact_id":%q,"frequency":"MONTHLY","start_date":"2026-01-01","lines":[{"description":"x","quantity":"1","unit_price":"10","tax_rate":"0"}]}`, contactID)},
		{"missing contact", `{"name":"T","frequency":"MONTHLY","start_date":"2026-01-01","lines":[{"description":"x","quantity":"1","unit_price":"10","tax_rate":"0"}]}`},
		{"no lines", fmt.Sprintf(`{"name":"T","contact_id":%q,"frequency":"MONTHLY","start_date":"2026-01-01","lines":[]}`, contactID)},
		{"bad frequency", fmt.Sprintf(`{"name":"T","contact_id":%q,"frequency":"DECADE","start_date":"2026-01-01","lines":[{"description":"x","quantity":"1","unit_price":"10","tax_rate":"0"}]}`, contactID)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := e.do(http.MethodPost, "/recurring-invoices", c.body)
			require.Equal(t, http.StatusBadRequest, status, string(body))
		})
	}
}

// TestRecurringHiddenMatter: a template linked to a hidden restricted matter is not visible to others.
func TestRecurringHiddenMatter(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contactID, matterID := e.seedClient(t, "CUSTOMER", &restricted)

	// Owner can create a template with the restricted matter.
	body := fmt.Sprintf(`{
		"name":"Restricted retainer","contact_id":%q,"matter_id":%q,
		"invoice_type":"SALES","frequency":"MONTHLY","start_date":"2026-01-01",
		"payment_terms_days":14,
		"lines":[{"description":"Fee","quantity":"1","unit_price":"500","tax_rate":"0"}]
	}`, contactID, matterID)
	status, respBody := e.do(http.MethodPost, "/recurring-invoices", body)
	require.Equal(t, http.StatusCreated, status, string(respBody))
	var ri recurringDoc
	require.NoError(t, json.Unmarshal(respBody, &ri))

	// A viewer with no access to the matter gets 404 on get.
	viewer := e.as("viewer")
	status, respBody = viewer.do(http.MethodGet, "/recurring-invoices/"+ri.ID, "")
	require.Equal(t, http.StatusNotFound, status, string(respBody))

	for _, action := range []string{"pause", "resume"} {
		status, respBody = viewer.do(http.MethodPost, "/recurring-invoices/"+ri.ID+"/"+action, "")
		require.Equal(t, http.StatusNotFound, status, string(respBody))
	}

	// And the template is excluded from list.
	status, respBody = viewer.do(http.MethodGet, "/recurring-invoices", "")
	require.Equal(t, http.StatusOK, status, string(respBody))
	var list []recurringDoc
	require.NoError(t, json.Unmarshal(respBody, &list))
	for _, item := range list {
		require.NotEqual(t, ri.ID, item.ID, "restricted template should not appear in list for viewer")
	}
}

func TestRecurringUpdateRejectsEmptyName(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	ri := e.createRecurring(t, contactID, "2026-01-01")

	status, body := e.do(http.MethodPut, "/recurring-invoices/"+ri.ID, `{"name":""}`)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	status, body = e.do(http.MethodGet, "/recurring-invoices/"+ri.ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var after recurringDoc
	require.NoError(t, json.Unmarshal(body, &after))
	require.Equal(t, ri.Name, after.Name)
}

func TestRecurringGenerateDueConcurrentCreatesOneInvoice(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	ri := e.createRecurring(t, contactID, time.Now().Format("2006-01-02"))

	var wg sync.WaitGroup
	start := make(chan struct{})
	codes := make([]int, 2)
	bodies := make([][]byte, 2)
	for i := range codes {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			codes[idx], bodies[idx] = e.do(http.MethodPost, "/recurring-invoices/generate-due", "")
		}(i)
	}
	close(start)
	wg.Wait()

	generated := 0
	for i, code := range codes {
		require.Equal(t, http.StatusOK, code, string(bodies[i]))
		var results []generationResult
		require.NoError(t, json.Unmarshal(bodies[i], &results))
		for _, result := range results {
			require.Equal(t, ri.ID, result.RecurringInvoiceID)
			require.Equal(t, "generated", result.Status)
			generated++
		}
	}
	require.Equal(t, 1, generated)
	status, body := e.do(http.MethodGet, "/invoices?contact_id="+contactID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var invoices []invoiceDoc
	require.NoError(t, json.Unmarshal(body, &invoices))
	require.Len(t, invoices, 1, "concurrent due generation must create exactly one invoice")
}

func TestRecurringGenerateDueHidesHeldAndRestrictedTemplates(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	date := "2026-01-01"
	held := e.createRecurring(t, contact, date)
	visible := e.createRecurring(t, contact, date)
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".recurring_invoices SET source_state='held' WHERE id=?", held.ID).Error)
	body := strings.Replace(e.createRecurringBody(contact, date), "{", fmt.Sprintf(`{"matter_id":%q,`, matter), 1)
	status, response := e.do(http.MethodPost, "/recurring-invoices", body)
	require.Equal(t, http.StatusCreated, status, string(response))
	var hidden recurringDoc
	require.NoError(t, json.Unmarshal(response, &hidden))
	status, response = e.as("accountant").do(http.MethodPost, "/recurring-invoices/generate-due", "")
	require.Equal(t, http.StatusOK, status, string(response))
	var got []generationResult
	require.NoError(t, json.Unmarshal(response, &got))
	require.Len(t, got, 1)
	require.Equal(t, visible.ID, got[0].RecurringInvoiceID)
	require.NotContains(t, string(response), held.ID)
	require.NotContains(t, string(response), hidden.ID)
}

func TestRecurringScheduledSkipsLegacyInvalidItem(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	supplier, _ := e.seedClient(t, "SUPPLIER", nil)
	date := "2026-01-01"
	body := strings.Replace(e.createRecurringBody(contact, date), `"unit_price"`, `"discount_percent":"101","unit_price"`, 1)
	status, response := e.do(http.MethodPost, "/recurring-invoices", body)
	require.Equal(t, http.StatusBadRequest, status, string(response))
	body = strings.Replace(e.createRecurringBody(supplier, date), `"SALES"`, `"CREDIT_NOTE"`, 1)
	status, response = e.do(http.MethodPost, "/recurring-invoices", body)
	require.Equal(t, http.StatusBadRequest, status, string(response))
	bad := e.createRecurring(t, contact, date)
	good := e.createRecurring(t, contact, date)
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".recurring_invoice_lines SET discount_percent=101 WHERE recurring_invoice_id=?", bad.ID).Error)
	today, err := time.Parse(time.DateOnly, date)
	require.NoError(t, err)
	require.NoError(t, e.db.Transaction(func(tx *gorm.DB) error {
		c := call{tx: tx, svc: accounting.NewServiceWithRepository(accounting.NewGORMRepository(tx))}
		generated, err := c.recurringSvc().GenerateScheduled(t.Context(), e.schema, e.tenant.ID, e.user, today)
		require.True(t, generated)
		return err
	}))
	var generated []string
	require.NoError(t, e.db.Table(e.schema+".invoices").Pluck("recurring_invoice_id", &generated).Error)
	require.Equal(t, []string{good.ID}, generated)
}

func TestRecurringBatchIsolatesAmountOverflow(t *testing.T) {
	for _, scheduled := range []bool{false, true} {
		t.Run(fmt.Sprint("scheduled=", scheduled), func(t *testing.T) {
			e := newLedgerEnv(t)
			contact, _ := e.seedClient(t, "CUSTOMER", nil)
			const date = "2026-01-01"
			bad := e.createRecurring(t, contact, date)
			good := e.createRecurring(t, contact, date)
			require.NoError(t, e.db.Exec("UPDATE "+e.schema+".recurring_invoice_lines SET unit_price=9999999999999999999, quantity=1000 WHERE recurring_invoice_id=?", bad.ID).Error)
			if scheduled {
				today, err := time.Parse(time.DateOnly, date)
				require.NoError(t, err)
				require.NoError(t, e.db.Transaction(func(tx *gorm.DB) error {
					c := call{tx: tx, svc: accounting.NewServiceWithRepository(accounting.NewGORMRepository(tx))}
					generated, err := c.recurringSvc().GenerateScheduled(t.Context(), e.schema, e.tenant.ID, e.user, today)
					require.True(t, generated)
					return err
				}))
			} else {
				status, body := e.do(http.MethodPost, "/recurring-invoices/generate-due", "")
				require.Equal(t, http.StatusOK, status, string(body))
				require.Contains(t, string(body), "Review the recurring invoice template before generating again")
				require.NotContains(t, string(body), "22003")
				require.NotContains(t, string(body), "9999999999999999999")
			}
			var generated []string
			require.NoError(t, e.db.Table(e.schema+".invoices").Pluck("recurring_invoice_id", &generated).Error)
			require.Equal(t, []string{good.ID}, generated)
			var n int
			require.NoError(t, e.db.Table(e.schema+".recurring_invoices").Where("id = ?", bad.ID).Select("generated_count").Scan(&n).Error)
			require.Zero(t, n)
		})
	}
}

func TestRecurringManualDueRollsBackUnexpectedLinkFailure(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	template := e.createRecurring(t, contact, "2026-01-01")
	require.NoError(t, e.db.Exec("ALTER TABLE "+e.schema+".invoices ADD CONSTRAINT no_template_link CHECK (recurring_invoice_id IS NULL)").Error)
	status, body := e.do(http.MethodPost, "/recurring-invoices/generate-due", "")
	require.Equal(t, http.StatusInternalServerError, status, string(body))
	require.NotContains(t, string(body), "no_template_link")
	var invoices int64
	require.NoError(t, e.db.Table(e.schema+".invoices").Count(&invoices).Error)
	require.Zero(t, invoices)
	var n int
	require.NoError(t, e.db.Table(e.schema+".recurring_invoices").Where("id = ?", template.ID).Select("generated_count").Scan(&n).Error)
	require.Zero(t, n)
}

// A bad line reports its 1-based index in both Create and Update, including inactive and foreign accounts.
func TestRecurringRejectsBadSecondLine(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	revenue := e.rev
	inactive := e.account("4990", "REVENUE")
	status, body := e.do(http.MethodDelete, "/accounts/"+inactive, "")
	require.Equal(t, http.StatusOK, status, string(body))

	line := func(extra string) string {
		return `{"description":"x","quantity":"1","unit_price":"10","tax_rate":"0"` + extra + `}`
	}
	withLines := func(second string) string {
		return fmt.Sprintf(`{"name":"T","contact_id":%q,"frequency":"MONTHLY","start_date":"2026-01-01","lines":[%s,%s]}`,
			contactID, line(`,"account_id":`+fmt.Sprintf("%q", revenue)), second)
	}
	for name, second := range map[string]string{
		"inactive account": line(`,"account_id":` + fmt.Sprintf("%q", inactive)),
		"unknown account":  line(`,"account_id":"` + uuid.NewString() + `"`),
		"negative price":   `{"description":"x","quantity":"1","unit_price":"-1","tax_rate":"0"}`,
	} {
		t.Run(name, func(t *testing.T) {
			status, body := e.do(http.MethodPost, "/recurring-invoices", withLines(second))
			require.Equal(t, http.StatusBadRequest, status, string(body))
			require.Contains(t, string(body), "line 2:")
		})
	}
	require.Equal(t, 0, e.countRows("recurring_invoices"))

	ri := e.createRecurring(t, contactID, "2026-01-01")
	update := `{"lines":[{"description":"x","quantity":"1","unit_price":"10","tax_rate":"0"},{"description":"y","quantity":"1","unit_price":"-5","tax_rate":"0"}]}`
	status, body = e.do(http.MethodPut, "/recurring-invoices/"+ri.ID, update)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	require.Contains(t, string(body), "line 2:")
}
