package invoicing

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
)

// Control accounts invoice postings resolve by code. Migrations seed them for every firm.
const (
	receivablesAccountCode    = "1200"
	payablesAccountCode       = "2100"
	taxAccountCode            = "2200" // HST collected on sales
	itcAccountCode            = "1210" // HST paid on purchases (input tax credits)
	defaultRevenueAccountCode = "4100"
	defaultExpenseAccountCode = "5900"

	postingReason = "Invoice ledger posting"
	voidReason    = "Invoice voided"
)

// post creates and posts the document's journal entry and returns its ID.
//
// Sales invoice:   Dr Receivables (total)  Cr Revenue (net, per account, rate and code)  Cr HST payable
// Purchase bill:   Dr Expense (net, ...)   Dr ITC receivable                           Cr Payables (total)
// Credit notes mirror their side. Non-recoverable input tax is added to the expense leg.
// The tax leg is the remainder, so the entry always balances.
func (s *Service) post(ctx context.Context, schema, userID string, inv *Invoice) (string, error) {
	accounts, err := s.ledger.ListAccounts(ctx, schema, inv.TenantID, true)
	if err != nil {
		return "", fmt.Errorf("list accounts: %w", err)
	}
	byCode := make(map[string]string, len(accounts))
	for _, a := range accounts {
		byCode[a.Code] = a.ID
	}
	require := func(code, purpose string) (string, error) {
		if id, ok := byCode[code]; ok {
			return id, nil
		}
		return "", conflict("active ledger account %s (%s) is missing from the chart of accounts", code, purpose)
	}

	payables := inv.InvoiceType.IsPayablesSide()
	controlCode, controlPurpose, lineCode, taxCode, taxPurpose := receivablesAccountCode, "receivables", defaultRevenueAccountCode, taxAccountCode, "HST payable"
	if payables {
		controlCode, controlPurpose, lineCode, taxCode, taxPurpose = payablesAccountCode, "payables", defaultExpenseAccountCode, itcAccountCode, "HST input tax credits"
	}
	controlID, err := require(controlCode, controlPurpose)
	if err != nil {
		return "", err
	}
	defaultLineID, err := require(lineCode, "default line account")
	if err != nil {
		return "", err
	}

	type legKey struct{ account, rate, code string }
	var order []legKey
	net := map[legKey]decimal.Decimal{}
	legs := map[legKey]InvoiceLine{}
	tax := inv.Total.Sub(inv.Subtotal)
	for _, l := range inv.Lines {
		account := defaultLineID
		if l.AccountID != nil && *l.AccountID != "" {
			account = *l.AccountID
		}
		code := ""
		if l.TaxCodeID != nil {
			code = *l.TaxCodeID
		}
		key := legKey{account, l.TaxRate.String(), code}
		if _, seen := net[key]; !seen {
			order = append(order, key)
			legs[key] = l
		}
		net[key] = net[key].Add(l.LineSubtotal)
		if payables && l.ITCPercent != nil {
			nonRecoverable := l.LineTax.Sub(taxcodes.RecoverableTax(l.LineTax, *l.ITCPercent))
			net[key] = net[key].Add(nonRecoverable)
			tax = tax.Sub(nonRecoverable)
		}
	}

	// Sales credit revenue and debit receivables; purchases and customer credit notes debit the net.
	netIsDebit := inv.InvoiceType == InvoiceTypePurchase || inv.InvoiceType == InvoiceTypeCreditNote
	leg := func(account string, amount decimal.Decimal, debit bool) accounting.CreateJournalEntryLineReq {
		l := accounting.CreateJournalEntryLineReq{AccountID: account, Description: inv.InvoiceNumber, Currency: inv.Currency, ExchangeRate: inv.ExchangeRate}
		if debit {
			l.DebitAmount = amount
		} else {
			l.CreditAmount = amount
		}
		return l
	}
	var lines []accounting.CreateJournalEntryLineReq
	for _, key := range order {
		if net[key].IsZero() {
			continue // free lines stay on the invoice; a zero journal line is invalid
		}
		l := leg(key.account, net[key], netIsDebit)
		l.TaxRate, l.TaxCodeID = legs[key].TaxRate, legs[key].TaxCodeID
		lines = append(lines, l)
	}
	if !tax.IsZero() {
		taxID, err := require(taxCode, taxPurpose)
		if err != nil {
			return "", err
		}
		lines = append(lines, leg(taxID, tax, netIsDebit))
	}
	control := leg(controlID, inv.Total, !netIsDebit)
	if netIsDebit {
		lines = append(lines, control)
	} else {
		lines = append([]accounting.CreateJournalEntryLineReq{control}, lines...)
	}

	if l, ok := baseRoundingLine(lines, inv); ok {
		l.AccountID = lines[1].AccountID // the first net (or tax) leg absorbs the cent
		if netIsDebit {
			l.AccountID = lines[0].AccountID
		}
		lines = append(lines, l)
	}

	sourceID := inv.ID
	entry, err := s.ledger.CreateJournalEntry(ctx, schema, inv.TenantID, &accounting.CreateJournalEntryRequest{
		EntryDate:   inv.IssueDate,
		Description: fmt.Sprintf("%s %s", description(inv.InvoiceType), inv.InvoiceNumber),
		Reference:   inv.InvoiceNumber,
		SourceType:  accounting.SourceTypeInvoice,
		SourceID:    &sourceID,
		UserID:      userID,
		Lines:       lines,
	})
	if err != nil {
		return "", fmt.Errorf("create invoice journal entry: %w", err)
	}
	if err := s.ledger.PostJournalEntry(ctx, schema, inv.TenantID, entry.ID, userID, postingReason); err != nil {
		return "", fmt.Errorf("post invoice journal entry: %w", err)
	}
	return entry.ID, nil
}

func description(t InvoiceType) string {
	switch t {
	case InvoiceTypePurchase:
		return "Purchase invoice"
	case InvoiceTypeCreditNote:
		return "Credit note"
	case InvoiceTypePurchaseCreditNote:
		return "Supplier credit note"
	}
	return "Sales invoice"
}

// baseRoundingLine returns a base-currency line that offsets the cent the ledger's per-line
// base rounding can leave between debits and credits on a foreign-currency document.
func baseRoundingLine(lines []accounting.CreateJournalEntryLineReq, inv *Invoice) (accounting.CreateJournalEntryLineReq, bool) {
	diff := decimal.Zero
	for _, l := range lines {
		rate := l.ExchangeRate
		if rate.IsZero() {
			rate = decimal.NewFromInt(1)
		}
		diff = diff.Add(l.DebitAmount.Mul(rate).Round(2)).Sub(l.CreditAmount.Mul(rate).Round(2))
	}
	if diff.IsZero() {
		return accounting.CreateJournalEntryLineReq{}, false
	}
	// Empty currency posts in the firm's base currency at rate 1.
	l := accounting.CreateJournalEntryLineReq{Description: inv.InvoiceNumber + " FX rounding"}
	if diff.IsPositive() {
		l.CreditAmount = diff
	} else {
		l.DebitAmount = diff.Neg()
	}
	return l, true
}
