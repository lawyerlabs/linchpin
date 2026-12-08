package statements

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// ParseCSV / header helpers (ported from legacy mappers/csv_test.go)
// ---------------------------------------------------------------------------

func TestParseCSVNormalizesHeadersAndSkipsEmptyRows(t *testing.T) {
	parsed, err := parseCSV(" Date ;Debit/Credit (D/C);Beneficiary's account\n2026-03-15;D;EE123\n ; ; \n", "statement")
	require.NoError(t, err)

	require.Len(t, parsed.rows, 1)
	assert.Equal(t, "2026-03-15", field(parsed.rows[0], parsed.index, "date"))
	assert.Equal(t, "D", field(parsed.rows[0], parsed.index, "debit_credit_d_c"))
	assert.Equal(t, "EE123", field(parsed.rows[0], parsed.index, "beneficiarys_account"))
	assert.True(t, hasAnyHeader(parsed.index, "Beneficiary's account", "missing"))
	assert.False(t, hasAnyHeader(parsed.index, "missing"))
}

func TestParseCSVDetectsCommonDelimiters(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    rune
	}{
		{"comma", "date,amount,description\n2026-03-15,10,Payment", ','},
		{"semicolon", "date;amount;description\n2026-03-15;10;Payment", ';'},
		{"tab", "date\tamount\tdescription\n2026-03-15\t10\tPayment", '\t'},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, detectDelimiter(tt.content))
			parsed, err := parseCSV(tt.content, "statement")
			require.NoError(t, err)
			require.Len(t, parsed.rows, 1)
			assert.Equal(t, "Payment", field(parsed.rows[0], parsed.index, "description"))
		})
	}
}

func TestParseCSVRejectsEmptyAndMalformedContent(t *testing.T) {
	_, err := parseCSV("  \n\t", "statement")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "statement CSV is empty")

	_, err = parseCSV("date,amount\n2026-03-15,\"10", "statement")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read statement CSV row 2")

	_, err = parseCSV("\"date", "statement")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read statement CSV header")
}

func TestNormalizeHeaderRemovesPunctuationAndRepeatedSeparators(t *testing.T) {
	assert.Equal(t, "beneficiarys_remitters_account", normalizeHeader(" Beneficiary's/remitter's account "))
	assert.Equal(t, "debit_credit_d_c", normalizeHeader("Debit/Credit (D/C)"))
	assert.Equal(t, "account_service_provider_ref", normalizeHeader("Account service provider ref"))
	assert.Equal(t, "account_ref", normalizeHeader(" `Account´ -- Ref. "))
}

func TestFieldIgnoresMissingAndShortRecords(t *testing.T) {
	index := buildIndex([]string{"date", "description"})
	assert.Equal(t, "", field([]string{"2026-03-15"}, index, "description"))
	assert.Equal(t, "", field([]string{"2026-03-15"}, index, "missing"))
}

// ---------------------------------------------------------------------------
// Generic / internal layout (ported from legacy mappers/generic/transactions_test.go)
// ---------------------------------------------------------------------------

func TestParseGenericFullLayout(t *testing.T) {
	rows, err := parseGeneric("date;value_date;amount;currency;source_account;description;reference;counterparty_name;counterparty_account;external_id\n2026-03-15;2026-03-16;100.00;EUR;EE999;Client payment;REF-1;Acme;EE111;ext-1\n")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "2026-03-15", rows[0].Date)
	assert.Equal(t, "2026-03-16", rows[0].ValueDate)
	assert.Equal(t, "100.00", rows[0].Amount)
	assert.Equal(t, "EUR", rows[0].Currency)
	assert.Equal(t, "EE999", rows[0].SourceAccount)
	assert.Equal(t, "Client payment", rows[0].Description)
	assert.Equal(t, "REF-1", rows[0].Reference)
	assert.Equal(t, "Acme", rows[0].CounterpartyName)
	assert.Equal(t, "EE111", rows[0].CounterpartyAccount)
	assert.Equal(t, "ext-1", rows[0].ExternalID)
}

func TestParseGenericRequiresCoreFields(t *testing.T) {
	_, err := parseGeneric("date;amount\n2026-03-15;100.00\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires date, amount, and description")

	_, err = parseGeneric(" ")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bank transaction CSV is empty")
}

func TestParseGenericRejectsAllEmptyRows(t *testing.T) {
	_, err := parseGeneric("date;amount;description\n ; ; \n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "contains no transactions")
}

// ---------------------------------------------------------------------------
// Parse (registry) — ported from legacy mappers/registry/transactions_test.go
// ---------------------------------------------------------------------------

func TestParseAutoDetectsGenericCSV(t *testing.T) {
	rows, err := Parse("date,amount,description\n2026-03-15,42.00,Generic payment\n", "auto")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "2026-03-15", rows[0].Date)
	assert.Equal(t, "42.00", rows[0].Amount)
	assert.Equal(t, "Generic payment", rows[0].Description)
}

func TestParseAutoDetectsCAMT053(t *testing.T) {
	content, err := os.ReadFile("testdata/account_statement_camt053_official.xml")
	require.NoError(t, err)

	rows, err := Parse(string(content), "auto")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "GB12LHVB04031312345678", rows[0].SourceAccount)
	assert.Equal(t, "C0924B9E44C044D39A828B7E34F4D145", rows[0].ExternalID)
}

func TestParseExplicitCAMT053(t *testing.T) {
	content, err := os.ReadFile("testdata/account_statement_camt053_official.xml")
	require.NoError(t, err)
	rows, err := Parse(string(content), "CAMT053")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "GB12LHVB04031312345678", rows[0].SourceAccount)
}

func TestParseExplicitGeneric(t *testing.T) {
	rows, err := Parse("date;amount;description\n2026-03-15;42.00;Generic payment\n", "GENERIC")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "Generic payment", rows[0].Description)
}

func TestParseAutoDetectsOFX(t *testing.T) {
	content := "OFXHEADER:100\nDATA:OFXSGML\n\n<OFX>\n<STMTTRNRS><STMTRS><CURDEF>CAD\n<ACCTID>45521999\n<BANKTRANLIST><STMTTRN>\n<TRNTYPE>DEBIT\n<DTPOSTED>20260402\n<TRNAMT>-15.75\n<FITID>TX-1\n<NAME>RBC WEB PAY\n</STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></OFX>"
	rows, err := Parse(content, "auto")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "rbc web pay", strings.ToLower(rows[0].CounterpartyName))
}

func TestParseExplicitQFX(t *testing.T) {
	content := "OFXHEADER:100\nDATA:OFXSGML\n\n<OFX>\n<STMTTRNRS><STMTRS><CURDEF>CAD\n<ACCTID>45521999\n<BANKTRANLIST><STMTTRN>\n<TRNTYPE>CREDIT\n<DTPOSTED>20260402\n<TRNAMT>10.00\n<FITID>TX-2\n<NAME>STRIPE PAYOUT\n</STMTTRN></BANKTRANLIST></STMTRS></STMTTRNRS></OFX>"
	rows, err := Parse(content, "qfx")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "10.00", rows[0].Amount)
	assert.Equal(t, "45521999", rows[0].SourceAccount)
}

func TestParseEmptyFormat(t *testing.T) {
	rows, err := Parse("date,amount,description\n2026-03-15,10.00,Fee\n", "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
}

func TestParseUnsupportedFormat(t *testing.T) {
	_, err := Parse("date,amount,description\n2026-03-15,42.00,Generic payment\n", "other-bank")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unsupported bank statement import format "other-bank"`)
}

// ---------------------------------------------------------------------------
// Canadian bank CSV layouts
// ---------------------------------------------------------------------------

// RBC: "Transaction Date","Description 1","Description 2","CAD$","USD$"
func TestParseRBC(t *testing.T) {
	content := "\"Transaction Date\",\"Description 1\",\"Description 2\",\"CAD$\",\"USD$\"\n" +
		"03/15/2026,\"INTERAC PURCHASE\",\"TIM HORTONS #123\",-4.95,\n" +
		"03/16/2026,\"CLIENT DEPOSIT\",\"PAYROLL\",,1500.00\n"
	rows, err := Parse(content, "")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "2026-03-15", rows[0].Date)
	assert.Equal(t, "-4.95", rows[0].Amount)
	assert.Contains(t, rows[0].Description, "INTERAC PURCHASE")
	assert.Contains(t, rows[0].Description, "TIM HORTONS #123")
	// USD deposit
	assert.Equal(t, "1500.00", rows[1].Amount)
	assert.Equal(t, "USD", rows[1].Currency)
}

// TD: "Date","Description","Withdrawals","Deposits","Balance"
func TestParseTD(t *testing.T) {
	content := "Date,Description,Withdrawals,Deposits,Balance\n" +
		"03/15/2026,HYDRO ONE,120.00,,1200.00\n" +
		"03/16/2026,PAYROLL DEPOSIT,,2500.00,3700.00\n"
	rows, err := Parse(content, "")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "-120.00", rows[0].Amount)
	assert.Equal(t, "HYDRO ONE", rows[0].Description)
	assert.Equal(t, "2500.00", rows[1].Amount)
}

// Scotiabank: "Date","Description","Debit","Credit","Balance"
func TestParseScotiabank(t *testing.T) {
	content := "Date,Description,Debit,Credit,Balance\n" +
		"2026-03-15,FOOD BASICS,45.20,,3000.00\n" +
		"2026-03-16,CLIENT PAYMENT,,800.00,3800.00\n"
	rows, err := Parse(content, "")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "-45.20", rows[0].Amount)
	assert.Equal(t, "800.00", rows[1].Amount)
}

// BMO: "Date","Payee","Withdrawals","Deposits"
func TestParseBMO(t *testing.T) {
	content := "Date,Payee,Withdrawals,Deposits\n" +
		"2026-03-15,ROGERS WIRELESS,99.00,\n" +
		"2026-03-16,ETRANSFER RECEIVED,,500.00\n"
	rows, err := Parse(content, "")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "-99.00", rows[0].Amount)
	assert.Equal(t, "ROGERS WIRELESS", rows[0].Description)
	assert.Equal(t, "500.00", rows[1].Amount)
}

// CIBC: "Date","Description","Debit","Credit"
func TestParseCIBC(t *testing.T) {
	content := "Date,Description,Debit,Credit\n" +
		"2026-03-15,LCBO,34.56,\n" +
		"2026-03-16,GOVERNMENT BENEFIT,,1200.00\n"
	rows, err := Parse(content, "")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "-34.56", rows[0].Amount)
	assert.Equal(t, "1200.00", rows[1].Amount)
}

func TestGenericZeroWithdrawalUsesDeposit(t *testing.T) {
	rows, err := Parse("Date,Description,Debit,Credit\n2026-01-05,Fee refund,0.00,12.50\n", "generic")
	if err != nil || len(rows) != 1 || rows[0].Amount != "12.50" {
		t.Fatalf("got %+v, %v", rows, err)
	}
}

func TestCSVDateOrder(t *testing.T) {
	rows, err := Parse("Date,Description,Amount\n03/04/2026,a,1\n25/04/2026,b,2\n", "generic")
	require.NoError(t, err)
	assert.Equal(t, "2026-04-03", rows[0].Date) // 25/04 proves the file is day-first
	rows, err = Parse("Date,Description,Amount\n03/04/2026,a,1\n", "generic")
	require.NoError(t, err)
	assert.Equal(t, "2026-03-04", rows[0].Date) // ambiguous: Canadian banks export month-first
	_, err = Parse("Date,Description,Amount\n25/04/2026,a,1\n04/25/2026,b,2\n", "generic")
	require.Error(t, err)
}

func TestCSVAmountValidation(t *testing.T) {
	_, err := Parse("Date,Description,Withdrawals,Deposits\n2026-01-05,x,abc,\n", "generic")
	require.ErrorContains(t, err, "invalid amount")
	rows, err := Parse("Date,Description,Amount\n2026-01-05,x,\"(1,200.50)\"\n", "generic")
	require.NoError(t, err)
	assert.Equal(t, "-1200.50", rows[0].Amount)
}

func TestParseRejectsOversize(t *testing.T) {
	_, err := Parse(strings.Repeat("x", MaxSize+1), "generic")
	require.Error(t, err)
}
