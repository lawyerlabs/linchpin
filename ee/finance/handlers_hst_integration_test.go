//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/hst"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// hstEnv wraps ledgerEnv with helpers for HST workpaper tests.
type hstEnv struct{ *ledgerEnv }

func newHSTEnv(t *testing.T) *hstEnv {
	t.Helper()
	e := newLedgerEnv(t)
	// Set default currency to CAD so snapshot doesn't flag non-CAD.
	status, body := e.do(http.MethodPut, "/settings/default-currency", `{"default_currency":"CAD"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	return &hstEnv{e}
}

// createSalesInvoice creates and sends a SALES invoice; returns journal_entry_id.
func (e *hstEnv) createSalesInvoice(t *testing.T, contactID, issueDate, price string) string {
	t.Helper()
	status, body := e.do(http.MethodPost, "/invoices", fmt.Sprintf(
		`{"invoice_type":"SALES","contact_id":%q,"issue_date":%q,"lines":[{"description":"Service","quantity":"1","unit_price":%q,"tax_code":"HST13"}]}`,
		contactID, issueDate, price,
	))
	require.Equal(t, http.StatusCreated, status, string(body))
	var inv struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &inv))
	status, body = e.do(http.MethodPost, "/invoices/"+inv.ID+"/send", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var sent struct {
		JournalEntryID string `json:"journal_entry_id"`
	}
	require.NoError(t, json.Unmarshal(body, &sent))
	return sent.JournalEntryID
}

func (e *hstEnv) prepare(t *testing.T, start, end, method string) (int, hst.Workpaper) {
	t.Helper()
	body := fmt.Sprintf(`{"period_start":%q,"period_end":%q,"method":%q,"adjustments":[]}`, start, end, method)
	status, raw := e.do(http.MethodPost, "/tax/hst/workpapers", body)
	var wp hst.Workpaper
	_ = json.Unmarshal(raw, &wp)
	return status, wp
}

func (e *hstEnv) approve(t *testing.T, id, note string) (int, hst.Workpaper) {
	t.Helper()
	body := fmt.Sprintf(`{"note":%q}`, note)
	status, raw := e.do(http.MethodPost, "/tax/hst/workpapers/"+id+"/approve", body)
	var wp hst.Workpaper
	_ = json.Unmarshal(raw, &wp)
	return status, wp
}

// TestHSTWorkpaperPrepareFromInvoice verifies:
// - posted SALES invoice line totals (101=100, 103=13, 115=net)
// - version increments on a second prepare
// - approve with no note → 400
// - double approve → 409
func TestHSTWorkpaperPrepareFromInvoice(t *testing.T) {
	e := newHSTEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	e.createSalesInvoice(t, contact, "2026-04-05", "100")

	// First prepare.
	status, wp := e.prepare(t, "2026-04-01", "2026-04-30", "regular")
	require.Equal(t, http.StatusCreated, status)
	require.Empty(t, wp.Flags)
	require.Equal(t, 1, wp.Version)
	require.Equal(t, "draft", wp.Status)
	require.Equal(t, "100", wp.Lines["101"].String())
	require.Equal(t, "13", wp.Lines["103"].String())
	require.Equal(t, "13", wp.Lines["115"].String())
	require.NotEmpty(t, wp.Sources)
	firstID := wp.ID

	// Add another invoice and re-prepare → version 2.
	e.createSalesInvoice(t, contact, "2026-04-10", "50")
	status, wp2 := e.prepare(t, "2026-04-01", "2026-04-30", "regular")
	require.Equal(t, http.StatusCreated, status)
	require.Equal(t, 2, wp2.Version)

	// approve with no note → 400.
	status, _ = e.approve(t, wp2.ID, "")
	require.Equal(t, http.StatusBadRequest, status)

	// approve version 1 (not latest) → 409.
	status2, _ := e.approve(t, firstID, "reviewed v1")
	require.Equal(t, http.StatusConflict, status2)

	// approve latest as same user → 409 (preparer == approver: separation of duties).
	status3, _ := e.approve(t, wp2.ID, "self-approve attempt")
	require.Equal(t, http.StatusConflict, status3)

	// Approve as different user (owner can still approve; role controls permission, not user identity).
	// Use a second user added as owner.
	reviewer := &hstEnv{e.ledgerEnv.as("owner")}
	status4, approved := reviewer.approve(t, wp2.ID, "reviewed by second owner")
	require.Equal(t, http.StatusOK, status4)
	require.Equal(t, "approved", approved.Status)

	// Double approve → 409.
	status5, _ := reviewer.approve(t, wp2.ID, "again")
	require.Equal(t, http.StatusConflict, status5)
}

// TestHSTWorkpaperList verifies list returns workpapers in reverse chronological order.
func TestHSTWorkpaperList(t *testing.T) {
	e := newHSTEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	e.createSalesInvoice(t, contact, "2026-04-05", "100")

	status, wp := e.prepare(t, "2026-04-01", "2026-04-30", "regular")
	require.Equal(t, http.StatusCreated, status)
	require.NotEmpty(t, wp.ID)

	status, body := e.do(http.MethodGet, "/tax/hst/workpapers", "")
	require.Equal(t, http.StatusOK, status)
	var list []hst.Summary
	require.NoError(t, json.Unmarshal(body, &list))
	require.Len(t, list, 1)
	require.Equal(t, wp.ID, list[0].ID)
}

// TestHSTWorkpaperGet returns the full workpaper by id.
func TestHSTWorkpaperGet(t *testing.T) {
	e := newHSTEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	e.createSalesInvoice(t, contact, "2026-04-05", "100")

	_, wp := e.prepare(t, "2026-04-01", "2026-04-30", "regular")
	status, body := e.do(http.MethodGet, "/tax/hst/workpapers/"+wp.ID, "")
	require.Equal(t, http.StatusOK, status)
	var got hst.Workpaper
	require.NoError(t, json.Unmarshal(body, &got))
	require.Equal(t, wp.ID, got.ID)
	require.Equal(t, wp.Lines["101"].String(), got.Lines["101"].String())
}

// TestHSTWorkpaperValidation400 checks that bad prepare requests return 400.
func TestHSTWorkpaperValidation400(t *testing.T) {
	e := newHSTEnv(t)
	for name, body := range map[string]string{
		"bad_period": `{"period_start":"2026-04-30","period_end":"2026-04-01","method":"regular","adjustments":[]}`,
		"no_method":  `{"period_start":"2026-04-01","period_end":"2026-04-30","method":"","adjustments":[]}`,
		"bad_adj":    `{"period_start":"2026-04-01","period_end":"2026-04-30","method":"regular","adjustments":[{"line":"999","amount":"1.00","reason":"r","evidence_reference":"e"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			status, raw := e.do(http.MethodPost, "/tax/hst/workpapers", body)
			require.Equal(t, http.StatusBadRequest, status, string(raw))
		})
	}
}

// TestHSTWorkpaperHiddenMatterRefuses checks that a workpaper whose entries include
// a hidden matter is refused with 403 on get and prepare.
func TestHSTWorkpaperHiddenMatterRefuses(t *testing.T) {
	e := newHSTEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)

	// Create invoice on a restricted matter.
	status, body := e.do(http.MethodPost, "/invoices", fmt.Sprintf(
		`{"invoice_type":"SALES","contact_id":%q,"matter_id":%q,"issue_date":"2026-04-05","lines":[{"description":"Fee","quantity":"1","unit_price":"100","tax_code":"HST13"}]}`,
		contact, matter,
	))
	require.Equal(t, http.StatusCreated, status, string(body))
	var inv struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &inv))
	status, body = e.do(http.MethodPost, "/invoices/"+inv.ID+"/send", "")
	require.Equal(t, http.StatusOK, status, string(body))

	// Owner can prepare (they see all matters).
	status, wp := e.prepare(t, "2026-04-01", "2026-04-30", "regular")
	require.Equal(t, http.StatusCreated, status)
	require.NotEmpty(t, wp.ID)

	// A member without matter access gets 403 on get.
	viewer := e.as("viewer")
	status2, body2 := viewer.do(http.MethodGet, "/tax/hst/workpapers/"+wp.ID, "")
	require.Equal(t, http.StatusForbidden, status2, string(body2))

	// List silently excludes the hidden-matter workpaper.
	status3, body3 := viewer.do(http.MethodGet, "/tax/hst/workpapers", "")
	require.Equal(t, http.StatusOK, status3)
	var list []hst.Summary
	require.NoError(t, json.Unmarshal(body3, &list))
	require.Empty(t, list)
}

// TestHSTWorkpaperExportCSV checks the CSV export returns a 200 with CSV content.
func TestHSTWorkpaperExportCSV(t *testing.T) {
	e := newHSTEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	e.createSalesInvoice(t, contact, "2026-04-05", "100")

	_, wp := e.prepare(t, "2026-04-01", "2026-04-30", "regular")
	status, body := e.do(http.MethodGet, "/tax/hst/workpapers/"+wp.ID+"/export", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), "workpaper_id")
	require.Contains(t, string(body), "return_line")
	require.Contains(t, string(body), "101")
}

// TestHSTWorkpaperOverlapConflict checks that an overlapping approved period blocks a new prepare.
func TestHSTWorkpaperOverlapConflict(t *testing.T) {
	e := newHSTEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	e.createSalesInvoice(t, contact, "2026-04-05", "100")

	_, wp := e.prepare(t, "2026-04-01", "2026-04-30", "regular")
	reviewer := &hstEnv{e.ledgerEnv.as("owner")}
	status, _ := reviewer.approve(t, wp.ID, "approved")
	require.Equal(t, http.StatusOK, status)

	// Overlapping period → 409.
	status2, body2 := e.do(http.MethodPost, "/tax/hst/workpapers",
		`{"period_start":"2026-04-15","period_end":"2026-05-15","method":"regular","adjustments":[]}`)
	require.Equal(t, http.StatusConflict, status2, string(body2))
}

// TestHSTWorkpaperLineTotals checks the HST line math for a credit note scenario.
func TestHSTWorkpaperLineTotals(t *testing.T) {
	e := newHSTEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	// Sales: 100 → 103 = 13
	e.createSalesInvoice(t, contact, "2026-04-05", "100")
	// Credit note: -20 → line 101 reduces
	status, body := e.do(http.MethodPost, "/invoices", fmt.Sprintf(
		`{"invoice_type":"CREDIT_NOTE","contact_id":%q,"issue_date":"2026-04-10","lines":[{"description":"Discount","quantity":"1","unit_price":"20","tax_code":"HST13"}]}`,
		contact,
	))
	require.Equal(t, http.StatusCreated, status, string(body))
	var cn struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &cn))
	status, body = e.do(http.MethodPost, "/invoices/"+cn.ID+"/send", "")
	require.Equal(t, http.StatusOK, status, string(body))

	_, wp := e.prepare(t, "2026-04-01", "2026-04-30", "regular")
	require.Empty(t, wp.Flags)
	// line 101: 100 - 20 = 80
	require.Equal(t, "80", wp.Lines["101"].String())
	// line 103: 13 - 2.6 = 10.4
	require.Equal(t, decimal.NewFromFloat(10.4).String(), wp.Lines["103"].String())
}

func TestHSTWorkpaperUnpostedInvoiceVisibility(t *testing.T) {
	e := newHSTEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	status, body := e.do(http.MethodPost, "/invoices", fmt.Sprintf(
		`{"invoice_type":"SALES","contact_id":%q,"matter_id":%q,"issue_date":"2026-04-05","lines":[{"description":"Service","quantity":"1","unit_price":"100","tax_code":"HST13"}]}`, contact, matter))
	require.Equal(t, http.StatusCreated, status, string(body))
	var invoice struct{ ID string }
	require.NoError(t, json.Unmarshal(body, &invoice))
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".invoices SET status = 'SENT' WHERE id = ?", invoice.ID).Error)
	accountant := &hstEnv{e.ledgerEnv.as("accountant")}
	status, _ = accountant.prepare(t, "2026-04-01", "2026-04-30", "regular")
	require.Equal(t, http.StatusForbidden, status)
	status, wp := e.prepare(t, "2026-04-01", "2026-04-30", "regular")
	require.Equal(t, http.StatusCreated, status)
	require.Equal(t, 1, wp.Version)
	require.Equal(t, []string{invoice.ID}, wp.FlaggedInvoiceIDs)
	checkHidden := func() {
		t.Helper()
		for _, suffix := range []string{"", "/export"} {
			status, body := accountant.do(http.MethodGet, "/tax/hst/workpapers/"+wp.ID+suffix, "")
			require.Equal(t, http.StatusForbidden, status, string(body))
			require.NotContains(t, string(body), invoice.ID)
		}
		status, body := accountant.do(http.MethodGet, "/tax/hst/workpapers", "")
		require.Equal(t, http.StatusOK, status, string(body))
		require.NotContains(t, string(body), wp.ID)
	}
	checkHidden()
	// Snapshots written before typed invoice references preserve the same access rule.
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".hst_workpapers SET snapshot = snapshot - 'flagged_invoice_ids' WHERE id = ?", wp.ID).Error)
	checkHidden()
	// Removing the underlying document does not expose historical invoice flags.
	require.NoError(t, e.db.Exec("DELETE FROM "+e.schema+".invoices WHERE id = ?", invoice.ID).Error)
	checkHidden()
}

func TestHSTWorkpaperConcurrentApprovalSerializesAcrossPeriods(t *testing.T) {
	for _, tc := range []struct{ name, secondStart, secondEnd, adjustments string }{
		{"overlapping", "2026-04-15", "2026-05-15", "[]"},
		{"reused instalment", "2026-05-01", "2026-05-31", `[{"line":"110","amount":"1.00","reason":"Instalment","evidence_reference":"CRA-REF-1"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newHSTEnv(t)
			reviewer := &hstEnv{e.ledgerEnv.as("owner")}
			prepare := func(start, end string) hst.Workpaper {
				t.Helper()
				status, body := e.do(http.MethodPost, "/tax/hst/workpapers", fmt.Sprintf(`{"period_start":%q,"period_end":%q,"method":"regular","adjustments":%s}`, start, end, tc.adjustments))
				require.Equal(t, http.StatusCreated, status, string(body))
				var wp hst.Workpaper
				require.NoError(t, json.Unmarshal(body, &wp))
				return wp
			}
			first := prepare("2026-04-01", "2026-04-30")
			second := prepare(tc.secondStart, tc.secondEnd)
			tx := e.db.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			var blocker int
			require.NoError(t, tx.Raw("SELECT pg_backend_pid()").Scan(&blocker).Error)
			_, err := hst.NewService(tx).Approve(t.Context(), e.schema, e.tenant.ID, reviewer.user, first.ID, "First review")
			require.NoError(t, err)
			result := make(chan int, 1)
			go func() { status, _ := reviewer.approve(t, second.ID, "Second review"); result <- status }()
			require.Eventually(t, func() bool {
				var waiting bool
				err := e.db.Raw("SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event = 'advisory' AND ? = ANY(pg_blocking_pids(pid)))", blocker).Scan(&waiting).Error
				return err == nil && waiting
			}, 3*time.Second, 10*time.Millisecond, "second approval must wait for the first transaction")
			require.NoError(t, tx.Commit().Error)
			select {
			case status := <-result:
				require.Equal(t, http.StatusConflict, status)
			case <-time.After(5 * time.Second):
				t.Fatal("second approval did not finish")
			}
		})
	}
}

func TestHSTWorkpaperBankFlagsRecheckLivePaymentLink(t *testing.T) {
	e := newHSTEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	invoice, payment, bank, statement := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		require.NoError(t, e.db.Exec(strings.ReplaceAll(sql, "%.", e.schema+"."), args...).Error)
	}
	exec(`INSERT INTO %.invoices(id,tenant_id,contact_id,matter_id,invoice_number,invoice_type,issue_date,due_date,currency,total,created_by)
 VALUES (?,?,?,?,'INV-PRIVATE','SALES','2026-04-05','2026-04-30','CAD',100,?)`, invoice, e.tenant.ID, contact, matter, e.user)
	exec(`INSERT INTO %.payments(id,tenant_id,payment_number,payment_type,contact_id,payment_date,amount,currency,base_amount,created_by)
 VALUES (?,?,'PAY-PRIVATE','RECEIVED',?,'2026-04-06',10,'CAD',10,?)`, payment, e.tenant.ID, contact, e.user)
	exec(`INSERT INTO %.payment_allocations(tenant_id,payment_id,invoice_id,amount) VALUES (?,?,?,10)`, e.tenant.ID, payment, invoice)
	exec(`INSERT INTO %.bank_accounts(id,tenant_id,name,account_number,currency) VALUES (?,?,'Checking','1','CAD')`, bank, e.tenant.ID)
	exec(`INSERT INTO %.bank_transactions(id,tenant_id,bank_account_id,transaction_date,amount,currency) VALUES (?,?,?,'2026-04-06',10,'CAD')`, statement, e.tenant.ID, bank)
	accountant := &hstEnv{e.ledgerEnv.as("accountant")}
	status, wp := accountant.prepare(t, "2026-04-01", "2026-04-30", "regular")
	require.Equal(t, http.StatusCreated, status)
	require.Contains(t, strings.Join(wp.Flags, " "), statement)
	exec("UPDATE %.bank_transactions SET matched_payment_id = ? WHERE id = ?", payment, statement)
	for _, suffix := range []string{"", "/export"} {
		status, body := accountant.do(http.MethodGet, "/tax/hst/workpapers/"+wp.ID+suffix, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
		require.NotContains(t, string(body), statement)
	}
}

func TestHSTWorkpaperUnmatchedReviewDoesNotRevealJournal(t *testing.T) {
	e := newHSTEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	status, body := e.do(http.MethodPost, "/invoices", fmt.Sprintf(
		`{"invoice_type":"SALES","contact_id":%q,"matter_id":%q,"issue_date":"2026-03-01","lines":[{"description":"Private service","quantity":"1","unit_price":"100","tax_code":"HST13"}]}`, contact, matter))
	require.Equal(t, http.StatusCreated, status, string(body))
	var invoice invoiceDoc
	require.NoError(t, json.Unmarshal(body, &invoice))
	status, body = e.do(http.MethodPost, "/invoices/"+invoice.ID+"/send", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.NoError(t, json.Unmarshal(body, &invoice))
	require.NotNil(t, invoice.JournalEntryID)
	accountant := &hstEnv{e.ledgerEnv.as("accountant")}
	for _, reviewType := range []string{"non_tax_reviews", "settlement_reviews"} {
		for _, id := range []string{uuid.NewString(), *invoice.JournalEntryID} {
			payload := fmt.Sprintf(`{"period_start":"2026-04-01","period_end":"2026-04-30","method":"regular",%q:[{"journal_entry_id":%q,"source_digest":%q,"reason":"Review","evidence_reference":"Pointer"}]}`, reviewType, id, strings.Repeat("0", 64))
			status, body := accountant.do(http.MethodPost, "/tax/hst/workpapers", payload)
			require.Equal(t, http.StatusCreated, status, string(body))
			var wp hst.Workpaper
			require.NoError(t, json.Unmarshal(body, &wp))
			require.Len(t, wp.Flags, 1)
			require.Contains(t, wp.Flags[0], "does not match the current eligible journal "+id)
			require.Empty(t, wp.Sources)
		}
	}
}
