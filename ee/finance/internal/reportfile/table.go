// Package reportfile makes the report display and downloads use the same rows.
package reportfile

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
)

type Table struct {
	Title    string     `json:"title"`
	Period   string     `json:"period"`
	Currency string     `json:"currency"`
	Columns  []string   `json:"columns"`
	Rows     [][]string `json:"rows"`

	// The financial columns are contiguous at the right of every report.
	moneyFrom int
}

func ReportTable(name, period, currency string, report any) Table {
	t := Table{Period: period, Currency: currency, Rows: [][]string{}}
	switch r := report.(type) {
	case *accounting.TrialBalance:
		t.Title = "Trial balance"
		t.Columns, t.moneyFrom = []string{"Account", "Name", "Debit", "Credit"}, 2
		for _, row := range r.Accounts {
			t.row([]string{row.AccountCode, row.AccountName}, row.DebitBalance, row.CreditBalance)
		}
		t.row([]string{"", "Total"}, r.TotalDebits, r.TotalCredits)
	case *accounting.BalanceSheet:
		t.Title = "Balance sheet"
		t.Columns, t.moneyFrom = []string{"Group", "Account", "Name", "Balance"}, 3
		t.accountRows("Assets", r.Assets)
		t.row([]string{"Assets", "", "Total assets"}, r.TotalAssets)
		t.accountRows("Liabilities", r.Liabilities)
		t.row([]string{"Liabilities", "", "Total liabilities"}, r.TotalLiabilities)
		t.accountRows("Equity", r.Equity)
		t.row([]string{"Equity", "", "Retained earnings"}, r.RetainedEarnings)
		t.row([]string{"Equity", "", "Total equity"}, r.TotalEquity)
	case *accounting.IncomeStatement:
		t.Title = "Income statement"
		t.Columns, t.moneyFrom = []string{"Group", "Account", "Name", "Amount"}, 3
		t.accountRows("Revenue", r.Revenue)
		t.row([]string{"Revenue", "", "Total revenue"}, r.TotalRevenue)
		t.accountRows("Expenses", r.Expenses)
		t.row([]string{"Expenses", "", "Total expenses"}, r.TotalExpenses)
		t.row([]string{"", "", "Net income"}, r.NetIncome)
	case []accounting.JournalEntry:
		t.Title = "General ledger"
		t.Columns, t.moneyFrom = []string{"Date", "Entry", "Account", "Description", "Debit", "Credit"}, 4
		for _, entry := range r {
			for _, line := range entry.Lines {
				description := line.Description
				if description == "" {
					description = entry.Description
				}
				account := line.AccountID
				if line.Account != nil {
					account = line.Account.Code + " " + line.Account.Name
				}
				t.row([]string{entry.EntryDate.Format(time.DateOnly), entry.EntryNumber, account, description}, line.BaseDebit, line.BaseCredit)
			}
		}
	case accounting.AgingReport:
		t.Title = "Aged receivables"
		if name == "aged-payables" {
			t.Title = "Aged payables"
		}
		t.Columns, t.moneyFrom = []string{"Contact", "Current", "1–30 days", "31–60 days", "61–90 days", "Over 90 days", "Total"}, 1
		for _, row := range r.Rows {
			t.ageRow(row.ContactName, row.AgingBuckets)
		}
		t.ageRow("Total", r.Totals)
	case accounting.CashFlowReport:
		t.Title = "Cash flow"
		t.Columns, t.moneyFrom = []string{"Account", "Name", "Inflow", "Outflow", "Net change"}, 2
		var inflows, outflows decimal.Decimal
		for _, row := range r.Rows {
			t.row([]string{row.AccountCode, row.AccountName}, row.Inflow, row.Outflow, row.NetChange)
			inflows, outflows = inflows.Add(row.Inflow), outflows.Add(row.Outflow)
		}
		t.row([]string{"", "Period total"}, inflows, outflows, r.NetChange)
		t.row([]string{"", "Opening cash", "", ""}, r.OpeningCash)
		t.row([]string{"", "Closing cash", "", ""}, r.ClosingCash)
	}
	return t
}

func (t *Table) row(labels []string, amounts ...decimal.Decimal) {
	// Retain one extra row so CheckSize can reject the full report without returning a partial file.
	if len(t.Rows) > MaxRows {
		return
	}
	for _, amount := range amounts {
		labels = append(labels, amount.StringFixed(2))
	}
	t.Rows = append(t.Rows, labels)
}

func (t *Table) accountRows(group string, balances []accounting.AccountBalance) {
	for _, row := range balances {
		t.row([]string{group, row.AccountCode, row.AccountName}, row.NetBalance)
	}
}

func (t *Table) ageRow(label string, b accounting.AgingBuckets) {
	t.row([]string{label}, b.Current, b.Days1To30, b.Days31To60, b.Days61To90, b.DaysOver90, b.Total)
}
