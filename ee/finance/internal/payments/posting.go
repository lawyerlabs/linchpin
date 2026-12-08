package payments

import (
	"context"
	"fmt"
	"strings"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
)

// Accounts payment postings resolve by code. Migrations seed them for every firm.
const (
	bankAccountCode        = "1100"
	receivablesAccountCode = "1200"
	payablesAccountCode    = "2100"
	postingReason          = "Payment ledger posting"
)

// post creates and posts the payment's journal entry. It returns the entry ID and the code of the
// bank account used.
//
// Received: Dr Bank, Cr Receivables.   Made: Dr Payables, Cr Bank.
// The whole amount moves the control account, including any unallocated part, so unapplied cash
// shows as a credit on receivables (or a debit on payables).
func (s *Service) post(ctx context.Context, schema string, p *Payment, bankAccount, actorID string) (string, string, error) {
	accounts, err := s.ledger.ListAccounts(ctx, schema, p.TenantID, true)
	if err != nil {
		return "", "", fmt.Errorf("list accounts: %w", err)
	}
	bank, err := resolveBank(accounts, bankAccount)
	if err != nil {
		return "", "", err
	}
	controlCode, purpose := receivablesAccountCode, "receivables"
	if p.PaymentType == PaymentTypeMade {
		controlCode, purpose = payablesAccountCode, "payables"
	}
	var controlID string
	for _, a := range accounts {
		if a.Code == controlCode {
			controlID = a.ID
		}
	}
	if controlID == "" {
		return "", "", conflict("active ledger account %s (%s) is missing from the chart of accounts", controlCode, purpose)
	}
	leg := func(account string, debit bool) accounting.CreateJournalEntryLineReq {
		l := accounting.CreateJournalEntryLineReq{AccountID: account, Description: p.PaymentNumber, Currency: p.Currency, ExchangeRate: p.ExchangeRate}
		if debit {
			l.DebitAmount = p.Amount
		} else {
			l.CreditAmount = p.Amount
		}
		return l
	}
	lines := []accounting.CreateJournalEntryLineReq{leg(bank.ID, true), leg(controlID, false)}
	if p.PaymentType == PaymentTypeMade {
		lines = []accounting.CreateJournalEntryLineReq{leg(controlID, true), leg(bank.ID, false)}
	}
	sourceID := p.ID
	entry, err := s.ledger.CreateJournalEntry(ctx, schema, p.TenantID, &accounting.CreateJournalEntryRequest{
		EntryDate:   p.PaymentDate,
		Description: "Payment " + p.PaymentNumber,
		Reference:   p.PaymentNumber,
		SourceType:  accounting.SourceTypePayment,
		SourceID:    &sourceID,
		UserID:      actorID,
		Lines:       lines,
	})
	if err != nil {
		return "", "", fmt.Errorf("create payment journal entry: %w", err)
	}
	if err := s.ledger.PostJournalEntry(ctx, schema, p.TenantID, entry.ID, actorID, postingReason); err != nil {
		return "", "", fmt.Errorf("post payment journal entry: %w", err)
	}
	return entry.ID, bank.Code, nil
}

// resolveBank finds the account money moves through: the active ASSET account named by ID or code,
// or Cash and Bank (1100) when none is named.
func resolveBank(accounts []accounting.Account, ref string) (accounting.Account, error) {
	ref = strings.TrimSpace(ref)
	want := ref
	if want == "" {
		want = bankAccountCode
	}
	for _, a := range accounts {
		if a.ID == want || a.Code == want {
			if a.AccountType != accounting.AccountTypeAsset {
				return accounting.Account{}, invalid("bank_account %s is not an asset account", want)
			}
			return a, nil
		}
	}
	if ref != "" {
		return accounting.Account{}, invalid("bank_account %s is not an active ledger account", ref)
	}
	return accounting.Account{}, conflict("active ledger account %s (cash and bank) is missing from the chart of accounts", bankAccountCode)
}
