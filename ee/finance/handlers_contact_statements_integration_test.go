//go:build ee && integration

package finance

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/reportfile"
)

func (e *ledgerEnv) statement(t *testing.T, contact, start, end string) accounting.ContactStatement {
	t.Helper()
	status, body := e.do("GET", "/contacts/"+contact+"/statement?start_date="+start+"&end_date="+end, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var statement accounting.ContactStatement
	require.NoError(t, json.Unmarshal(body, &statement))
	return statement
}

func (e *ledgerEnv) agingTotal(t *testing.T, endpoint, contact, day string) string {
	t.Helper()
	status, body := e.do("GET", "/reports/"+endpoint+"?as_of_date="+day, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var report accounting.AgingReport
	require.NoError(t, json.Unmarshal(body, &report))
	for _, row := range report.Rows {
		if row.ContactID == contact {
			return row.Total.String()
		}
	}
	return "0"
}

type statementView struct {
	Opening, Closing string
	Lines            [][3]string
}

func sectionView(s accounting.StatementSection) statementView {
	v := statementView{Opening: s.Opening.String(), Closing: s.Closing.String()}
	for _, line := range s.Lines {
		v.Lines = append(v.Lines, [3]string{line.Date + " " + line.Kind, line.Amount.String(), line.Balance.String()})
	}
	return v
}

func TestContactStatementBoundariesCreditsReversalsAndAgingTieOut(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "BOTH", nil)
	invoice := e.sentInvoice(t, "SALES", contact, "", "50")      // 113
	credit := e.sentInvoice(t, "CREDIT_NOTE", contact, "", "10") // 22.60
	e.sentInvoice(t, "PURCHASE", contact, "", "25")              // 56.50
	status, body := e.do("POST", "/invoices/"+credit.ID+"/credit-applications",
		fmt.Sprintf(`{"request_id":%q,"allocations":[{"invoice_id":%q,"amount":"20.00"}]}`, uuid.NewString(), invoice.ID))
	require.Equal(t, http.StatusCreated, status, string(body))
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".credit_note_applications SET applied_at='2026-03-20T12:00:00Z' WHERE credit_note_id=?", credit.ID).Error)
	// Paid on the last day of March and returned in April: the payment crosses the period end.
	payment := e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-03-31","amount":"60","allocations":[{"invoice_id":%q,"amount":"60"}]}`, invoice.ID), http.StatusCreated)
	status, body = e.do("POST", "/payments/"+payment.ID+"/reverse", `{"reason":"Returned payment","payment_date":"2026-04-02"}`)
	require.Equal(t, http.StatusCreated, status, string(body))

	march := e.statement(t, contact, "2026-03-01", "2026-03-31")
	require.Len(t, march.Sections, 2)
	require.Equal(t, "receivables", march.Sections[0].Side)
	// Same-day lines: documents by number, then payments; the CN-to-invoice application nets to zero.
	require.Equal(t, statementView{Opening: "0", Closing: "30.4", Lines: [][3]string{
		{"2026-03-01 credit_note", "-22.6", "-22.6"},
		{"2026-03-01 invoice", "113", "90.4"},
		{"2026-03-31 payment", "-60", "30.4"},
	}}, sectionView(march.Sections[0]))
	require.Equal(t, "payables", march.Sections[1].Side)
	require.Equal(t, "56.5", march.Sections[1].Closing.String())

	// The start date is inclusive: a period starting on the payment day opens before it.
	lastDay := e.statement(t, contact, "2026-03-31", "2026-03-31")
	require.Equal(t, statementView{Opening: "90.4", Closing: "30.4", Lines: [][3]string{{"2026-03-31 payment", "-60", "30.4"}}}, sectionView(lastDay.Sections[0]))
	// The end date is inclusive: the day before the payment excludes it.
	require.Equal(t, statementView{Opening: "0", Closing: "90.4", Lines: [][3]string{
		{"2026-03-01 credit_note", "-22.6", "-22.6"}, {"2026-03-01 invoice", "113", "90.4"},
	}}, sectionView(e.statement(t, contact, "2026-03-01", "2026-03-30").Sections[0]))

	april := e.statement(t, contact, "2026-04-01", "2026-04-30")
	require.Equal(t, statementView{Opening: "30.4", Closing: "90.4", Lines: [][3]string{{"2026-04-02 payment_reversal", "60", "90.4"}}}, sectionView(april.Sections[0]))
	require.Equal(t, statementView{Opening: "56.5", Closing: "56.5"}, sectionView(april.Sections[1]))

	// Unapplying the credit later shows on the day it happened.
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".credit_note_applications SET reversed_at='2026-05-05T12:00:00Z' WHERE credit_note_id=?", credit.ID).Error)
	may := e.statement(t, contact, "2026-05-01", "2026-05-31")
	require.Equal(t, "90.4", may.Sections[0].Opening.String())
	require.Equal(t, "90.4", may.Sections[0].Closing.String(), "unapplying moves the credit between two documents of the contact")

	for _, day := range []string{"2026-03-30", "2026-03-31", "2026-04-02", "2026-05-31"} {
		statement := e.statement(t, contact, "2026-03-01", day)
		require.Equal(t, e.agingTotal(t, "aged-receivables", contact, day), statement.Sections[0].Closing.String(), day)
		require.Equal(t, e.agingTotal(t, "aged-payables", contact, day), statement.Sections[1].Closing.String(), day)
	}

	status, body = e.do("GET", "/contacts/"+contact+"/balance-confirmation?as_of_date=2026-03-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var confirmation accounting.BalanceConfirmation
	require.NoError(t, json.Unmarshal(body, &confirmation))
	require.Equal(t, "30.4", confirmation.Receivables.Total.String())
	require.Equal(t, "56.5", confirmation.Payables.Total.String())

	other, _ := e.seedClient(t, "CUSTOMER", nil)
	e.sentInvoice(t, "SALES", other, "", "10")
	settled, _ := e.seedClient(t, "CUSTOMER", nil)
	paid := e.sentInvoice(t, "SALES", settled, "", "10")
	e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-03-02","amount":"22.6","allocations":[{"invoice_id":%q,"amount":"22.6"}]}`, paid.ID), http.StatusCreated)
	status, body = e.do("GET", "/reports/contact-balances?as_of_date=2026-03-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var balances accounting.ContactBalancesReport
	require.NoError(t, json.Unmarshal(body, &balances))
	require.Len(t, balances.Rows, 2, "the settled contact is omitted")
	require.Equal(t, "53", balances.TotalReceivable.String())
	require.Equal(t, "56.5", balances.TotalPayable.String())

	status, _ = e.do("GET", "/contacts/"+uuid.NewString()+"/statement?start_date=2026-03-01&end_date=2026-03-31", "")
	require.Equal(t, http.StatusNotFound, status)

	for _, path := range []string{
		"/contacts/" + contact + "/statement?start_date=2026-03-01&end_date=2026-04-30",
		"/contacts/" + contact + "/balance-confirmation?as_of_date=2026-03-31",
		"/reports/contact-balances?as_of_date=2026-03-31",
	} {
		status, body := e.do("GET", path+"&format=table", "")
		require.Equal(t, http.StatusOK, status, string(body))
		var table reportfile.Table
		require.NoError(t, json.Unmarshal(body, &table))
		require.NotEmpty(t, table.Rows)
		status, body = e.do("GET", path+"&format=csv", "")
		require.Equal(t, http.StatusOK, status, string(body))
		rows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
		require.NoError(t, err)
		require.Equal(t, table.Columns, rows[1])
		require.Equal(t, table.Rows, rows[2:])
		status, body = e.do("GET", path+"&format=pdf", "")
		require.Equal(t, http.StatusOK, status, string(body))
		require.True(t, bytes.HasPrefix(body, []byte("%PDF-")))
	}
}

func TestContactStatementRefusesHiddenActivity(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	mixed, matter := e.seedClient(t, "CUSTOMER", &restricted)
	visible := e.sentInvoice(t, "SALES", mixed, "", "50")
	hidden := e.sentInvoice(t, "SALES", mixed, matter, "40")
	open, _ := e.seedClient(t, "CUSTOMER", nil)
	e.sentInvoice(t, "SALES", open, "", "10")
	accountant := e.as("accountant")

	refused := func(path string) {
		t.Helper()
		for _, format := range []string{"json", "table", "csv", "pdf", "xlsx"} {
			status, body := accountant.do("GET", path+"&format="+format, "")
			require.Equal(t, http.StatusForbidden, status, string(body))
			for _, secret := range []string{mixed, hidden.ID, hidden.InvoiceNumber, "90.4", "113"} {
				require.NotContains(t, string(body), secret)
			}
		}
	}
	refused("/contacts/" + mixed + "/statement?start_date=2026-03-01&end_date=2026-03-31")
	refused("/contacts/" + mixed + "/balance-confirmation?as_of_date=2026-03-31")
	refused("/reports/contact-balances?as_of_date=2026-03-31")
	// Another contact's statement does not depend on the hidden matter.
	require.Equal(t, "22.6", accountant.statement(t, open, "2026-03-01", "2026-03-31").Sections[0].Closing.String())
	require.Equal(t, "203.4", e.statement(t, mixed, "2026-03-01", "2026-03-31").Sections[0].Closing.String())

	// A hidden invoice that is fully settled within the period still refuses it.
	e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-03-10","amount":"90.4","allocations":[{"invoice_id":%q,"amount":"90.4"}]}`, hidden.ID), http.StatusCreated)
	refused("/contacts/" + mixed + "/statement?start_date=2026-03-01&end_date=2026-03-31")
	// A settled hidden invoice still contributes to later balances, as in the aging reports.
	refused("/contacts/" + mixed + "/statement?start_date=2026-04-01&end_date=2026-04-30")
	refused("/contacts/" + mixed + "/balance-confirmation?as_of_date=2026-04-30")
	// The owner sees every line.
	require.Len(t, e.statement(t, mixed, "2026-03-01", "2026-03-31").Sections[0].Lines, 3)
	require.Equal(t, "113", e.agingTotal(t, "aged-receivables", mixed, "2026-04-30"))
	_ = visible
}

func TestContactStatementShowsVoidOnItsAccountingDate(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	sent := e.sentInvoice(t, "SALES", contact, "", "50")
	e.invoiceAction(t, sent.ID, "void", http.StatusOK)
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".journal_entries SET entry_date='2026-04-01' WHERE source_type='VOID' AND source_id=?", *sent.JournalEntryID).Error)

	statement := e.statement(t, contact, "2026-03-15", "2026-04-30")
	require.Len(t, statement.Sections, 1, "a customer statement has no payables section without activity")
	require.Equal(t, statementView{Opening: "113", Closing: "0", Lines: [][3]string{{"2026-04-01 void", "-113", "0"}}}, sectionView(statement.Sections[0]))
	require.Equal(t, e.agingTotal(t, "aged-receivables", contact, "2026-03-31"), e.statement(t, contact, "2026-03-01", "2026-03-31").Sections[0].Closing.String())
}

// PostgreSQL sorts names by collation ("acme" before "Bravo"), not by bytes; a BOTH contact
// must still be one row with both sides.
func TestContactBalancesCombinesBothSidesOfAContact(t *testing.T) {
	e := newLedgerEnv(t)
	acme, _ := e.seedClient(t, "CUSTOMER", nil)
	bravo, _ := e.seedClient(t, "BOTH", nil)
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".contacts SET name='acme' WHERE id=?", acme).Error)
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".contacts SET name='Bravo' WHERE id=?", bravo).Error)
	e.sentInvoice(t, "SALES", acme, "", "10")     // 22.60
	e.sentInvoice(t, "SALES", bravo, "", "50")    // 113
	e.sentInvoice(t, "PURCHASE", bravo, "", "25") // 56.50

	status, body := e.do("GET", "/reports/contact-balances?as_of_date=2026-03-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var balances accounting.ContactBalancesReport
	require.NoError(t, json.Unmarshal(body, &balances))
	var got [][4]string
	for _, row := range balances.Rows {
		got = append(got, [4]string{row.ContactID, row.ContactName, row.Receivable.String(), row.Payable.String()})
	}
	require.Equal(t, [][4]string{{acme, "acme", "22.6", "0"}, {bravo, "Bravo", "113", "56.5"}}, got)
	require.Equal(t, "135.6", balances.TotalReceivable.String())
	require.Equal(t, "56.5", balances.TotalPayable.String())
}

// A reversal on the payment's own day shows both lines; before the start date they net out of
// the opening balance.
func TestContactStatementShowsSameDayPaymentReversal(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	invoice := e.sentInvoice(t, "SALES", contact, "", "50") // 113
	for _, day := range []string{"2026-03-10", "2026-03-31"} {
		payment := e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":%q,"amount":"40","allocations":[{"invoice_id":%q,"amount":"40"}]}`, day, invoice.ID), http.StatusCreated)
		status, body := e.do("POST", "/payments/"+payment.ID+"/reverse", fmt.Sprintf(`{"reason":"Bounced","payment_date":%q}`, day))
		require.Equal(t, http.StatusCreated, status, string(body))
	}

	require.Equal(t, statementView{Opening: "0", Closing: "113", Lines: [][3]string{
		{"2026-03-01 invoice", "113", "113"},
		{"2026-03-10 payment", "-40", "73"}, {"2026-03-10 payment_reversal", "40", "113"},
		{"2026-03-31 payment", "-40", "73"}, {"2026-03-31 payment_reversal", "40", "113"},
	}}, sectionView(e.statement(t, contact, "2026-03-01", "2026-03-31").Sections[0]))
	// The pair on the day before start is inside the opening balance.
	april := e.statement(t, contact, "2026-04-01", "2026-04-30")
	require.Equal(t, statementView{Opening: "113", Closing: "113"}, sectionView(april.Sections[0]))
	require.Equal(t, e.agingTotal(t, "aged-receivables", contact, "2026-03-31"), april.Sections[0].Opening.String())
}

// Applying a credit note at one rate to an invoice at another moves the base balance; a same-day
// unapplication shows both lines.
func TestContactStatementShowsSameDayCreditApplicationReversal(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	docs := map[string]string{}
	for typ, rate := range map[string]string{"SALES": "1.3", "CREDIT_NOTE": "1.25"} {
		status, body := e.do(http.MethodPost, "/invoices", fmt.Sprintf(`{"invoice_type":%q,"contact_id":%q,"issue_date":"2026-03-01",
			"currency":"USD","exchange_rate":%q,"lines":[{"description":"Fee","quantity":"1","unit_price":"100","tax_code":"HST13"}]}`, typ, contact, rate))
		require.Equal(t, http.StatusCreated, status, string(body))
		var inv invoiceDoc
		require.NoError(t, json.Unmarshal(body, &inv))
		docs[typ] = e.invoiceAction(t, inv.ID, "send", http.StatusOK).ID
	}
	opening := e.agingTotal(t, "aged-receivables", contact, "2026-03-01")
	for _, day := range []string{"2026-03-10", "2026-03-31"} {
		status, body := e.do("POST", "/invoices/"+docs["CREDIT_NOTE"]+"/credit-applications",
			fmt.Sprintf(`{"request_id":%q,"allocations":[{"invoice_id":%q,"amount":"10.00"}]}`, uuid.NewString(), docs["SALES"]))
		require.Equal(t, http.StatusCreated, status, string(body))
		var apps []struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(body, &apps))
		status, body = e.do("DELETE", "/credit-applications/"+apps[0].ID, "")
		require.Equal(t, http.StatusOK, status, string(body))
		require.NoError(t, e.db.Exec("UPDATE "+e.schema+".credit_note_applications SET applied_at=?, reversed_at=? WHERE id=?",
			day+"T09:00:00Z", day+"T15:00:00Z", apps[0].ID).Error)
	}

	march := sectionView(e.statement(t, contact, "2026-03-02", "2026-03-31").Sections[0])
	// 10 USD leaves the invoice at 1.3 and the credit note at 1.25: a base movement of -0.5.
	require.Equal(t, statementView{Opening: opening, Closing: opening, Lines: [][3]string{
		{"2026-03-10 credit_application", "-0.5", march.Lines[0][2]}, {"2026-03-10 credit_application_reversal", "0.5", opening},
		{"2026-03-31 credit_application", "-0.5", march.Lines[0][2]}, {"2026-03-31 credit_application_reversal", "0.5", opening},
	}}, march)
	april := e.statement(t, contact, "2026-04-01", "2026-04-30")
	require.Equal(t, statementView{Opening: opening, Closing: opening}, sectionView(april.Sections[0]))
	require.Equal(t, e.agingTotal(t, "aged-receivables", contact, "2026-03-31"), april.Sections[0].Opening.String())
}
