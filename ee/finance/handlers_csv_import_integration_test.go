//go:build ee && integration

package finance

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// uploadCSV posts csv as the single "file" part of a multipart request.
func (e *ledgerEnv) uploadCSV(path, csvBody string) (int, []byte) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "import.csv")
	require.NoError(e.t, err)
	_, err = io.WriteString(part, csvBody)
	require.NoError(e.t, err)
	require.NoError(e.t, mw.Close())
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	out, _ := io.ReadAll(rec.Body)
	return rec.Code, out
}

// postCSV is uploadCSV without testing.T calls, so it is safe to run from goroutines. Each call
// builds its own request and recorder.
func postCSV(router http.Handler, path, csvBody string) (int, string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "import.csv")
	if err != nil {
		return 0, "", err
	}
	if _, err := io.WriteString(part, csvBody); err != nil {
		return 0, "", err
	}
	if err := mw.Close(); err != nil {
		return 0, "", err
	}
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	out, _ := io.ReadAll(rec.Body)
	return rec.Code, string(out), nil
}

// countRows returns the number of rows in a tenant table, for no-partial-write assertions.
func (e *ledgerEnv) countRows(table string) int {
	e.t.Helper()
	var n int64
	require.NoError(e.t, e.db.Raw(fmt.Sprintf("SELECT COUNT(*) FROM %q.%s", e.schema, table)).Scan(&n).Error)
	return int(n)
}

const expenseHeader = "import_key,expense_date,merchant,amount,expense_account_id,payment_account_id,description,contact_id,currency\n"

func TestCSVExpenseImportExchangeRate(t *testing.T) {
	e := newLedgerEnv(t)
	exp, pay := e.seedExpenseAccounts(t)
	csv := "import_key,expense_date,merchant,amount,expense_account_id,payment_account_id,currency,exchange_rate\n" +
		fmt.Sprintf("k-rate,2026-11-01,Staples,120.00,%s,%s,USD,1.375\n", exp, pay)

	status, body := e.uploadCSV("/expenses/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	var rate decimal.Decimal
	require.NoError(t, e.db.Raw(fmt.Sprintf("SELECT exchange_rate FROM %q.expenses WHERE merchant = ?", e.schema), "Staples").Scan(&rate).Error)
	require.True(t, rate.Equal(decimal.RequireFromString("1.375")), rate.String())
}

func TestCSVExpenseImportValidPreviewAndCommit(t *testing.T) {
	e := newLedgerEnv(t)
	exp, pay := e.seedExpenseAccounts(t)
	csv := expenseHeader + fmt.Sprintf("k-1,2026-11-01,Staples,120.00,%s,%s,office,,\n", exp, pay)

	status, body := e.uploadCSV("/expenses/import?preview=true", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"preview":true`)
	require.Equal(t, 0, e.countRows("expenses"), "preview must not write")

	status, body = e.uploadCSV("/expenses/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"imported":1`)
	require.Equal(t, 1, e.countRows("expenses"))
}

// Finding: bad row reports its physical line and nothing is written.
func TestCSVExpenseImportBadRowRollsBackAll(t *testing.T) {
	e := newLedgerEnv(t)
	exp, pay := e.seedExpenseAccounts(t)
	csv := expenseHeader +
		fmt.Sprintf("k-1,2026-11-01,Good,10.00,%s,%s,,,\n", exp, pay) +
		fmt.Sprintf("k-2,not-a-date,Bad,10.00,%s,%s,,,\n", exp, pay)

	status, body := e.uploadCSV("/expenses/import", csv)
	require.Equal(t, http.StatusUnprocessableEntity, status, string(body))
	require.Contains(t, string(body), `"row":3`)
	require.Equal(t, 0, e.countRows("expenses"), "a bad row must leave no partial records")
	require.Equal(t, 0, e.countRows("finance_import_records"))
}

// Finding: replay of identical content returns duplicate and writes nothing new.
func TestCSVExpenseImportReplayIsDuplicate(t *testing.T) {
	e := newLedgerEnv(t)
	exp, pay := e.seedExpenseAccounts(t)
	csv := expenseHeader + fmt.Sprintf("k-1,2026-11-01,Staples,120.00,%s,%s,,,\n", exp, pay)

	status, body := e.uploadCSV("/expenses/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.uploadCSV("/expenses/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"duplicates":1`)
	require.Equal(t, 1, e.countRows("expenses"))
}

// Finding: same key with different content is a conflict, not a duplicate. Equal amount and date
// alone do not make rows the same.
func TestCSVExpenseImportChangedContentConflicts(t *testing.T) {
	e := newLedgerEnv(t)
	exp, pay := e.seedExpenseAccounts(t)
	first := expenseHeader + fmt.Sprintf("k-1,2026-11-01,Staples,120.00,%s,%s,,,\n", exp, pay)
	changed := expenseHeader + fmt.Sprintf("k-1,2026-11-01,Other,120.00,%s,%s,,,\n", exp, pay)

	status, body := e.uploadCSV("/expenses/import", first)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.uploadCSV("/expenses/import", changed)
	require.Equal(t, http.StatusConflict, status, string(body))
	require.Contains(t, string(body), "conflicts with different content")
	require.Equal(t, 1, e.countRows("expenses"))
}

// Finding: a valid-looking row with the same amount and date under a different key is imported.
func TestCSVExpenseImportSameAmountDateDifferentKeyNotDuplicate(t *testing.T) {
	e := newLedgerEnv(t)
	exp, pay := e.seedExpenseAccounts(t)
	csv := expenseHeader +
		fmt.Sprintf("k-1,2026-11-01,Staples,120.00,%s,%s,,,\n", exp, pay) +
		fmt.Sprintf("k-2,2026-11-01,Staples,120.00,%s,%s,,,\n", exp, pay)

	status, body := e.uploadCSV("/expenses/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"imported":2`)
	require.Equal(t, 2, e.countRows("expenses"))
}

// Finding: header width mismatch and blank lines are errors, not skipped.
func TestCSVImportRejectsShortAndBlankLines(t *testing.T) {
	e := newLedgerEnv(t)
	exp, pay := e.seedExpenseAccounts(t)

	short := expenseHeader + fmt.Sprintf("k-1,2026-11-01,Staples,120.00,%s\n", exp)
	status, body := e.uploadCSV("/expenses/import", short)
	require.Equal(t, http.StatusBadRequest, status, string(body))

	blank := expenseHeader + fmt.Sprintf("k-1,2026-11-01,Staples,120.00,%s,%s,,,\n,,,,,,,,\n", exp, pay)
	status, body = e.uploadCSV("/expenses/import", blank)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	require.Equal(t, 0, e.countRows("expenses"))
}

// Finding: each import route declares create_entries, which the host enforces at request time, so
// a member whose rights are revoked after preview cannot commit. The module router does not
// apply host permission checks, so this asserts the declared permission on the route.
func TestCSVImportRoutesDeclareCreatePermission(t *testing.T) {
	want := map[string]bool{"/assets/import": true, "/expenses/import": true, "/recurring-invoices/import": true}
	for _, r := range Module().Routes {
		if want[r.Path] && r.Method == http.MethodPost {
			require.Equal(t, moduleapi.PermCreateEntries, r.Permission, r.Path)
			delete(want, r.Path)
		}
	}
	require.Empty(t, want, "every CSV import route must be registered")
}

// Finding: an invalid recurring group names its template key and aborts the whole commit.
func TestCSVRecurringBadGroupNamesTemplate(t *testing.T) {
	e := newLedgerEnv(t)
	header := "import_key,name,contact_id,frequency,start_date,line_description,quantity,unit_price,tax_treatment\n"
	csv := header +
		"tmpl-a,Retainer,,MONTHLY,2026-01-01,Fee,1,100.00,\n" +
		"tmpl-b,Other,,MONTHLY,2026-01-01,Fee,1,50.00,\n"

	status, body := e.uploadCSV("/recurring-invoices/import", csv)
	require.Equal(t, http.StatusUnprocessableEntity, status, string(body))
	require.Contains(t, string(body), `"template_key":"tmpl-a"`)
	require.Contains(t, string(body), `"template_key":"tmpl-b"`)
	require.Equal(t, 0, e.countRows("recurring_invoices"))
}

// Finding: asset useful life must be a full integer and residual must parse exactly.
func TestCSVRecurringInvalidImportKeysArePerRowErrors(t *testing.T) {
	e := newLedgerEnv(t)
	header := "import_key,name,contact_id,frequency,start_date,line_description,quantity,unit_price\n"
	csv := header +
		",Retainer,,MONTHLY,2026-01-01,Fee,1,100.00\n" +
		"bad\x01key,Other,,MONTHLY,2026-01-01,Fee,1,50.00\n" +
		"valid,Good,,MONTHLY,2026-01-01,Fee,1,25.00\n"

	status, body := e.uploadCSV("/recurring-invoices/import?preview=true", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"row":2`)
	require.Contains(t, string(body), `"row":3`)
	require.NotContains(t, string(body), `"template_key":""`)
	require.Equal(t, 0, e.countRows("recurring_invoices"))
}

type csvResp struct {
	code int
	body string
	err  error
}

// runConcurrent posts each batch to path at the same time, released by one barrier. It fails the
// test if any request does not finish within the timeout, which is how a lock deadlock shows up.
func runConcurrent(t *testing.T, router http.Handler, path string, batches ...string) []csvResp {
	t.Helper()
	start := make(chan struct{})
	out := make(chan csvResp, len(batches))
	for _, b := range batches {
		go func(body string) {
			<-start
			code, s, err := postCSV(router, path, body)
			out <- csvResp{code: code, body: s, err: err}
		}(b)
	}
	close(start)
	var res []csvResp
	timeout := time.After(60 * time.Second)
	for range batches {
		select {
		case r := <-out:
			res = append(res, r)
		case <-timeout:
			t.Fatalf("concurrent CSV imports did not finish within 60s: possible deadlock")
		}
	}
	return res
}

// Concurrent identical replays of one key yield one stored expense and no 500 or 409: the second
// request waits on the key lock, then sees the first commit's record and counts a duplicate.
func TestCSVExpenseImportConcurrentIdenticalReplay(t *testing.T) {
	e := newLedgerEnv(t)
	exp, pay := e.seedExpenseAccounts(t)
	for i := range 3 {
		// Each round uses a fresh key so the rounds are independent.
		batch := expenseHeader + fmt.Sprintf("k-race-%d,2026-11-01,Staples,120.00,%s,%s,,,\n", i, exp, pay)
		results := runConcurrent(t, e.router, "/expenses/import", batch, batch)
		imported, dups := 0, 0
		for _, r := range results {
			require.NoError(t, r.err)
			require.Equal(t, http.StatusOK, r.code, r.body)
			if strings.Contains(r.body, `"imported":1`) {
				imported++
			}
			if strings.Contains(r.body, `"duplicates":1`) {
				dups++
			}
		}
		require.Equal(t, 1, imported, "exactly one request imports")
		require.Equal(t, 1, dups, "the other request is a duplicate")
	}
	require.Equal(t, 3, e.countRows("expenses"), "one stored expense per key")
	require.Equal(t, 3, e.countRows("finance_import_records"))
}

// Batches that name the same two keys in opposite order must both finish. Sorted lock acquisition
// keeps them from deadlocking.
func TestCSVExpenseImportReversedKeyBatchesDoNotDeadlock(t *testing.T) {
	e := newLedgerEnv(t)
	exp, pay := e.seedExpenseAccounts(t)
	row := func(k string) string {
		return fmt.Sprintf("%s,2026-11-01,Staples,10.00,%s,%s,,,\n", k, exp, pay)
	}
	ab := expenseHeader + row("dl-a") + row("dl-b")
	ba := expenseHeader + row("dl-b") + row("dl-a")

	results := runConcurrent(t, e.router, "/expenses/import", ab, ba)
	imported := 0
	for _, r := range results {
		require.NoError(t, r.err)
		require.Equal(t, http.StatusOK, r.code, r.body)
		// Each batch sees its two keys either as new (one batch) or as replays of the other's.
		if strings.Contains(r.body, `"imported":2`) {
			imported++
		} else {
			require.Contains(t, r.body, `"duplicates":2`, r.body)
		}
	}
	require.Equal(t, 1, imported, "exactly one batch imports both keys")
	require.Equal(t, 2, e.countRows("expenses"), "one stored expense per key")
}

func TestCSVAssetRejectsPartialNumbers(t *testing.T) {
	e := newLedgerEnv(t)
	csv := "import_key,name,purchase_date,purchase_cost,useful_life_months,residual_value\n" +
		"a-1,Laptop,2026-01-01,1200.00,36x,0\n"
	status, body := e.uploadCSV("/assets/import", csv)
	require.Equal(t, http.StatusUnprocessableEntity, status, string(body))
	require.Contains(t, string(body), "useful_life_months must be a positive integer")
	require.Equal(t, 0, e.countRows("fixed_assets"))
}

const assetHeader = "import_key,name,purchase_date,purchase_cost,useful_life_months,residual_value\n"

// Assets have no matter reference (only supplier_id and category_id), so there is no restricted-matter case.
func TestCSVAssetImportPreviewAndCommit(t *testing.T) {
	e := newLedgerEnv(t)
	csv := assetHeader + "a-1,Laptop,2026-01-01,1200.00,36,0\n"

	status, body := e.uploadCSV("/assets/import?preview=true", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"preview":true`)
	require.Equal(t, 0, e.countRows("fixed_assets"), "preview must not write")

	status, body = e.uploadCSV("/assets/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"imported":1`)
	require.Equal(t, 1, e.countRows("fixed_assets"))
}

func TestCSVAssetImportBadRowRollsBackAll(t *testing.T) {
	e := newLedgerEnv(t)
	csv := assetHeader +
		"a-1,Laptop,2026-01-01,1200.00,36,0\n" +
		"a-2,Desk,not-a-date,300.00,60,0\n"

	status, body := e.uploadCSV("/assets/import", csv)
	require.Equal(t, http.StatusUnprocessableEntity, status, string(body))
	require.Contains(t, string(body), `"row":3`)
	require.Equal(t, 0, e.countRows("fixed_assets"), "a bad row must leave no partial records")
	require.Equal(t, 0, e.countRows("finance_import_records"))
}

func TestCSVAssetImportReplayIsDuplicate(t *testing.T) {
	e := newLedgerEnv(t)
	csv := assetHeader + "a-1,Laptop,2026-01-01,1200.00,36,0\n"

	status, body := e.uploadCSV("/assets/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.uploadCSV("/assets/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"duplicates":1`)
	require.Equal(t, 1, e.countRows("fixed_assets"))
}

func TestCSVAssetImportChangedContentConflicts(t *testing.T) {
	e := newLedgerEnv(t)
	first := assetHeader + "a-1,Laptop,2026-01-01,1200.00,36,0\n"
	changed := assetHeader + "a-1,Laptop,2026-01-01,1300.00,36,0\n"

	status, body := e.uploadCSV("/assets/import", first)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.uploadCSV("/assets/import", changed)
	require.Equal(t, http.StatusConflict, status, string(body))
	require.Contains(t, string(body), "conflicts with different content")
	require.Equal(t, 1, e.countRows("fixed_assets"))
}

const recurringHeader = "import_key,name,contact_id,frequency,start_date,line_description,quantity,unit_price\n"

func TestCSVRecurringImportPreviewAndCommit(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	csv := recurringHeader + fmt.Sprintf("tmpl-1,Retainer,%s,MONTHLY,2026-01-01,Fee,1,100.00\n", contactID)

	status, body := e.uploadCSV("/recurring-invoices/import?preview=true", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"preview":true`)
	require.Equal(t, 0, e.countRows("recurring_invoices"), "preview must not write")

	status, body = e.uploadCSV("/recurring-invoices/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"imported":1`)
	require.Equal(t, 1, e.countRows("recurring_invoices"))
}

// A valid template and a bad template in one commit: neither is stored.
func TestCSVRecurringBadRowRollsBackAll(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	csv := recurringHeader +
		fmt.Sprintf("tmpl-a,Retainer,%s,MONTHLY,2026-01-01,Fee,1,100.00\n", contactID) +
		fmt.Sprintf("tmpl-b,Other,%s,MONTHLY,not-a-date,Fee,1,50.00\n", contactID)

	status, body := e.uploadCSV("/recurring-invoices/import", csv)
	require.Equal(t, http.StatusUnprocessableEntity, status, string(body))
	require.Contains(t, string(body), `"template_key":"tmpl-b"`)
	require.Equal(t, 0, e.countRows("recurring_invoices"), "a bad group must leave no partial records")
	require.Equal(t, 0, e.countRows("finance_import_records"))
}

func TestCSVRecurringImportReplayIsDuplicate(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	csv := recurringHeader + fmt.Sprintf("tmpl-1,Retainer,%s,MONTHLY,2026-01-01,Fee,1,100.00\n", contactID)

	status, body := e.uploadCSV("/recurring-invoices/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.uploadCSV("/recurring-invoices/import", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"duplicates":1`)
	require.Equal(t, 1, e.countRows("recurring_invoices"))
}

func TestCSVRecurringImportChangedContentConflicts(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	first := recurringHeader + fmt.Sprintf("tmpl-1,Retainer,%s,MONTHLY,2026-01-01,Fee,1,100.00\n", contactID)
	changed := recurringHeader + fmt.Sprintf("tmpl-1,Retainer,%s,MONTHLY,2026-01-01,Fee,1,200.00\n", contactID)

	status, body := e.uploadCSV("/recurring-invoices/import", first)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.uploadCSV("/recurring-invoices/import", changed)
	require.Equal(t, http.StatusConflict, status, string(body))
	require.Contains(t, string(body), "conflicts with different content")
	require.Equal(t, 1, e.countRows("recurring_invoices"))
}

// A member without a grant to a restricted matter cannot attach it through CSV. Preview and commit
// both report the row without echoing the hidden matter ID, and nothing is written.
func TestCSVRecurringRestrictedMatterHiddenFromMember(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contactID, matterID := e.seedClient(t, "CUSTOMER", &restricted)
	csv := "import_key,name,contact_id,matter_id,frequency,start_date,line_description,quantity,unit_price\n" +
		fmt.Sprintf("tmpl-1,Retainer,%s,%s,MONTHLY,2026-01-01,Fee,1,100.00\n", contactID, matterID)
	member := e.as("accountant")

	status, body := member.uploadCSV("/recurring-invoices/import?preview=true", csv)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"row":2`)
	require.NotContains(t, string(body), matterID)

	status, body = member.uploadCSV("/recurring-invoices/import", csv)
	require.Equal(t, http.StatusUnprocessableEntity, status, string(body))
	require.Contains(t, string(body), `"row":2`)
	require.NotContains(t, string(body), matterID)
	require.Equal(t, 0, e.countRows("recurring_invoices"))
	require.Equal(t, 0, e.countRows("finance_import_records"))
}

// A bad second line of a template is reported on its own physical row, not the template's first row.
func TestCSVRecurringSecondLineErrorNamesItsRow(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	header := "import_key,name,contact_id,frequency,start_date,line_description,quantity,unit_price,account_id\n"
	csv := header +
		fmt.Sprintf("tmpl-a,Retainer,%s,MONTHLY,2026-01-01,Fee,1,100.00,%s\n", contact, e.rev) +
		fmt.Sprintf("tmpl-a,Retainer,%s,MONTHLY,2026-01-01,Extra,1,50.00,%s\n", contact, "not-a-uuid")

	status, body := e.uploadCSV("/recurring-invoices/import", csv)
	require.Equal(t, http.StatusUnprocessableEntity, status, string(body))
	require.Contains(t, string(body), `"row":3`)
	require.Contains(t, string(body), `"template_key":"tmpl-a"`)
	require.NotContains(t, string(body), `"row":2`)
	require.Equal(t, 0, e.countRows("recurring_invoices"))
}
