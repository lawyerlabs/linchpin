package ledgercheck

import (
	"context"
	"fmt"
	"time"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Chart-of-accounts codes of the control accounts that invoices and payments post to.
const (
	receivablesAccountCode = "1200"
	payablesAccountCode    = "2100"
)

// Service checks that the ledger and the sub-ledgers agree.
type Service struct {
	repo Repository
}

// NewService creates a check on the given transaction.
func NewService(tx *gorm.DB) *Service {
	return &Service{repo: NewGORMRepository(tx)}
}

// NewServiceWithRepository creates a check with a custom repository (testing).
func NewServiceWithRepository(repo Repository) *Service { return &Service{repo: repo} }

// Check compares the control accounts with the sub-ledgers using the accounting service.
func (s *Service) Check(ctx context.Context, schemaName, tenantID, userID string, acct *accounting.Service) (*Report, error) {
	if err := s.repo.RequireVisibility(ctx, schemaName, tenantID, userID); err != nil {
		return nil, err
	}
	trial, err := acct.GetTrialBalance(ctx, schemaName, tenantID, userID, time.Now())
	if err != nil {
		return nil, fmt.Errorf("read ledger balances: %w", err)
	}

	subLedger, err := s.repo.SubLedgerBalances(ctx, schemaName, tenantID)
	if err != nil {
		return nil, fmt.Errorf("read sub-ledger balances: %w", err)
	}

	report := &Report{TenantID: tenantID}
	report.Receivables = side(ledgerBalance(trial, receivablesAccountCode, true), subLedger.Receivables)
	report.Payables = side(ledgerBalance(trial, payablesAccountCode, false), subLedger.Payables)

	for _, finding := range []struct {
		code, description string
		load              func(context.Context, string, string) (Aggregate, error)
	}{
		{UnpostedDocuments, "Sent or paid invoices and credit notes with no journal entry. They are in the sub-ledger but not the ledger; backfill them.", s.repo.UnpostedDocuments},
		{UnsupportedPaidAmounts, "Documents whose paid amount is more than the payments and credit applications recorded against them. The ledger still holds the receivable or payable.", s.repo.UnsupportedPaidAmounts},
		{UnpostedPayments, "Payments with no journal entry.", s.repo.UnpostedPayments},
		{UnallocatedPayments, "Payments not fully allocated to documents. They move the control account but not the sub-ledger.", s.repo.UnallocatedPayments},
	} {
		aggregate, err := finding.load(ctx, schemaName, tenantID)
		if err != nil {
			return nil, fmt.Errorf("check %s: %w", finding.code, err)
		}
		if aggregate.Count == 0 {
			continue
		}
		report.Findings = append(report.Findings, Finding{
			Code: finding.code, Description: finding.description,
			Count: aggregate.Count, Amount: aggregate.Amount, Examples: aggregate.Examples,
		})
	}

	report.Consistent = report.Receivables.Difference.IsZero() && report.Payables.Difference.IsZero() && len(report.Findings) == 0
	return report, nil
}

func side(ledger, subLedger decimal.Decimal) Side {
	return Side{Ledger: ledger, SubLedger: subLedger, Difference: ledger.Sub(subLedger)}
}

// ledgerBalance returns the balance of the account with code, debit-normal when debit is true.
func ledgerBalance(trial *accounting.TrialBalance, code string, debit bool) decimal.Decimal {
	for _, a := range trial.Accounts {
		if a.AccountCode != code {
			continue
		}
		if debit {
			return a.DebitBalance.Sub(a.CreditBalance)
		}
		return a.CreditBalance.Sub(a.DebitBalance)
	}
	return decimal.Zero
}
