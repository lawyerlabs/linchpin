// Package ledgercheck compares the general ledger with the invoice and payment sub-ledgers and
// lists the documents that explain a difference.
package ledgercheck

import "github.com/shopspring/decimal"

// Side is one control account against the sub-ledger that should agree with it.
type Side struct {
	Ledger     decimal.Decimal `json:"ledger"`
	SubLedger  decimal.Decimal `json:"sub_ledger"`
	Difference decimal.Decimal `json:"difference"`
}

// Finding is a kind of record that makes the two disagree, or that cannot be supported.
type Finding struct {
	Code        string          `json:"code"`
	Description string          `json:"description"`
	Count       int             `json:"count"`
	Amount      decimal.Decimal `json:"amount"`
	Examples    []string        `json:"examples,omitempty"`
}

// Finding codes.
const (
	UnpostedDocuments      = "UNPOSTED_DOCUMENTS"
	UnsupportedPaidAmounts = "UNSUPPORTED_PAID_AMOUNTS"
	UnpostedPayments       = "UNPOSTED_PAYMENTS"
	UnallocatedPayments    = "UNALLOCATED_PAYMENTS"
)

// Report is the result of a check.
type Report struct {
	TenantID    string    `json:"tenant_id"`
	Receivables Side      `json:"receivables"`
	Payables    Side      `json:"payables"`
	Findings    []Finding `json:"findings"`
	Consistent  bool      `json:"consistent"`
}

// Aggregate is what a repository returns for one kind of finding.
type Aggregate struct {
	Count    int
	Amount   decimal.Decimal
	Examples []string
}

// Balances are the sub-ledger totals.
type Balances struct {
	Receivables decimal.Decimal
	Payables    decimal.Decimal
}
