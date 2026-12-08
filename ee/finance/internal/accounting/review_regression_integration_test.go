//go:build integration

package accounting

import (
	"sync"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestVoidReversalIsReadableByReports(t *testing.T) {
	f := newFinanceFixture(t)
	e := f.draft(t, date(2026, 1, 10), "100.00", false)
	require.NoError(t, f.post(t, e.ID))

	rev, err := f.svc.VoidJournalEntry(t.Context(), f.schema, f.tenantID, e.ID, f.ownerID, "duplicate")
	require.NoError(t, err)
	require.Equal(t, sourceTypeVoid, rev.SourceType, "reversal is ledger-owned and inherits the original's visibility")
	require.Equal(t, e.ID, *rev.SourceID)

	tb, err := f.svc.GetTrialBalance(t.Context(), f.schema, f.tenantID, f.ownerID, date(2026, 12, 31))
	require.NoError(t, err)
	require.True(t, tb.IsBalanced)
	require.Empty(t, tb.Accounts, "original plus reversal nets every account to zero")

	got, err := f.svc.GetJournalEntry(t.Context(), f.schema, f.tenantID, f.ownerID, rev.ID)
	require.NoError(t, err)
	require.Equal(t, StatusPosted, got.Status)

	bal, err := f.svc.GetAccountBalance(t.Context(), f.schema, f.tenantID, f.ownerID, f.cashID, date(2026, 12, 31))
	require.NoError(t, err)
	require.True(t, bal.IsZero())
}

func TestClientSuppliedVoidSourceIsRejected(t *testing.T) {
	f := newFinanceFixture(t)
	_, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate:   date(2026, 1, 10),
		Description: "forged",
		SourceType:  "VOID",
		UserID:      f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.RequireFromString("5")},
			{AccountID: f.revenueID, CreditAmount: decimal.RequireFromString("5")},
		},
	})
	require.ErrorIs(t, err, ErrInvalidInput)
}

func TestPartialFXAndReversalNetCorrectly(t *testing.T) {
	f := newFinanceFixture(t)
	// 60 base in cash against 40 foreign revenue converted at rate 1.5 = 60 base.
	e, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate:   date(2026, 1, 10),
		Description: "fx",
		UserID:      f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.RequireFromString("60.00")},
			{AccountID: f.revenueID, CreditAmount: decimal.RequireFromString("40.00"), Currency: "USD", ExchangeRate: decimal.RequireFromString("1.5")},
		},
	})
	require.NoError(t, err)
	require.True(t, e.Lines[1].BaseCredit.Equal(decimal.RequireFromString("60")), "base credit %s", e.Lines[1].BaseCredit)
	stored, err := f.svc.GetJournalEntry(t.Context(), f.schema, f.tenantID, f.ownerID, e.ID)
	require.NoError(t, err)
	require.NoError(t, f.post(t, e.ID))
	rev, err := f.svc.VoidJournalEntry(t.Context(), f.schema, f.tenantID, e.ID, f.ownerID, "fx reversal")
	require.NoError(t, err)
	require.Len(t, rev.Lines, len(stored.Lines))
	for _, l := range rev.Lines {
		if l.AccountID == f.revenueID {
			require.Equal(t, "USD", l.Currency)
			require.True(t, l.BaseDebit.Equal(decimal.RequireFromString("60")), "reversal base debit %s", l.BaseDebit)
		}
	}
}

func TestGetPeriodBalancesExecutes(t *testing.T) {
	f := newFinanceFixture(t)
	e := f.draft(t, date(2026, 2, 1), "30.00", false)
	require.NoError(t, f.post(t, e.ID))
	balances, err := f.repo.GetPeriodBalances(t.Context(), f.schema, f.tenantID, f.ownerID, date(2026, 1, 1), date(2026, 3, 1))
	require.NoError(t, err)
	require.Len(t, balances, 1)
	require.Equal(t, f.revenueID, balances[0].AccountID)
}

func TestNegativeRevenueSurvivesFinancialStatements(t *testing.T) {
	f := newFinanceFixture(t)
	e := f.draft(t, date(2026, 1, 10), "100.00", false)
	require.NoError(t, f.post(t, e.ID))
	// Debit revenue 30 (a refund): revenue net becomes 70 credit, so make it negative with a larger debit.
	neg, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate:   date(2026, 1, 11),
		Description: "revenue reversal",
		UserID:      f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.revenueID, DebitAmount: decimal.RequireFromString("150.00")},
			{AccountID: f.cashID, CreditAmount: decimal.RequireFromString("150.00")},
		},
	})
	require.NoError(t, err)
	require.NoError(t, f.post(t, neg.ID))

	is, err := f.svc.GetIncomeStatement(t.Context(), f.schema, f.tenantID, f.ownerID, date(2026, 1, 1), date(2026, 12, 31))
	require.NoError(t, err)
	require.True(t, is.TotalRevenue.Equal(decimal.RequireFromString("-50")), "got %s", is.TotalRevenue)
}

func TestTrialBalanceShowsClosingColumns(t *testing.T) {
	f := newFinanceFixture(t)
	e := f.draft(t, date(2026, 1, 10), "100.00", false)
	require.NoError(t, f.post(t, e.ID))
	back := f.draft(t, date(2026, 1, 11), "100.00", false)
	require.NoError(t, f.post(t, back.ID))
	// Second entry is reverse direction: cash credit 30 nets 70 debit on the cash account.
	rev, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate:   date(2026, 1, 12),
		Description: "partial credit",
		UserID:      f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.revenueID, DebitAmount: decimal.RequireFromString("30.00")},
			{AccountID: f.cashID, CreditAmount: decimal.RequireFromString("30.00")},
		},
	})
	require.NoError(t, err)
	require.NoError(t, f.post(t, rev.ID))

	tb, err := f.svc.GetTrialBalance(t.Context(), f.schema, f.tenantID, f.ownerID, date(2026, 12, 31))
	require.NoError(t, err)
	require.True(t, tb.IsBalanced)
	for _, a := range tb.Accounts {
		if a.AccountID == f.cashID {
			require.True(t, a.DebitBalance.Equal(decimal.RequireFromString("170")), "debit closing %s", a.DebitBalance)
			require.True(t, a.CreditBalance.IsZero())
		}
		if a.AccountID == f.revenueID {
			require.True(t, a.DebitBalance.IsZero())
			require.True(t, a.CreditBalance.Equal(decimal.RequireFromString("170")), "credit closing %s", a.CreditBalance)
		}
	}
}

func TestMissingRecordsWrapNotFound(t *testing.T) {
	f := newFinanceFixture(t)
	_, err := f.svc.GetAccount(t.Context(), f.schema, f.tenantID, "00000000-0000-0000-0000-000000000001")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.svc.GetJournalEntry(t.Context(), f.schema, f.tenantID, f.ownerID, "00000000-0000-0000-0000-000000000001")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestRecurringTemplateCannotRewindOrDuplicate(t *testing.T) {
	f := newFinanceFixture(t)
	start := date(2026, 1, 1)
	tpl, err := f.svc.CreateJournalEntryTemplate(t.Context(), f.schema, f.tenantID, &CreateJournalEntryTemplateRequest{
		Name:               "rent",
		Frequency:          JournalEntryTemplateFrequencyMonthly,
		StartDate:          &start,
		NextGenerationDate: &start,
		UserID:             f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.RequireFromString("10")},
			{AccountID: f.revenueID, CreditAmount: decimal.RequireFromString("10")},
		},
	})
	require.NoError(t, err)

	// Generate Jan with an explicit date; schedule must advance to Feb.
	_, err = f.svc.GenerateJournalEntryTemplate(t.Context(), f.schema, f.tenantID, tpl.ID, &GenerateJournalEntryTemplateRequest{
		EntryDate: &start, UserID: f.ownerID,
	})
	require.NoError(t, err)
	// Explicitly generating the same Jan date again must not rewind or duplicate.
	_, err = f.svc.GenerateJournalEntryTemplate(t.Context(), f.schema, f.tenantID, tpl.ID, &GenerateJournalEntryTemplateRequest{
		EntryDate: &start, UserID: f.ownerID,
	})
	require.Error(t, err)
	got, err := f.svc.GetJournalEntryTemplate(t.Context(), f.schema, f.tenantID, tpl.ID)
	require.NoError(t, err)
	require.Equal(t, date(2026, 2, 1), *got.NextGenerationDate)
}

func TestConcurrentRecurringGenerationProducesOneEntry(t *testing.T) {
	f := newFinanceFixture(t)
	start := date(2026, 1, 1)
	tpl, err := f.svc.CreateJournalEntryTemplate(t.Context(), f.schema, f.tenantID, &CreateJournalEntryTemplateRequest{
		Name:               "rent",
		Frequency:          JournalEntryTemplateFrequencyMonthly,
		StartDate:          &start,
		NextGenerationDate: &start,
		UserID:             f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.RequireFromString("10")},
			{AccountID: f.revenueID, CreditAmount: decimal.RequireFromString("10")},
		},
	})
	require.NoError(t, err)

	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.svc.GenerateJournalEntryTemplate(t.Context(), f.schema, f.tenantID, tpl.ID, &GenerateJournalEntryTemplateRequest{
				EntryDate: &start, UserID: f.ownerID,
			})
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	require.Equal(t, 1, successes)
	entries, err := f.svc.ListJournalEntries(t.Context(), f.schema, f.tenantID, f.ownerID, 100)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestInactiveAccountRejectedForCreateAndPost(t *testing.T) {
	f := newFinanceFixture(t)
	e := f.draft(t, date(2026, 1, 10), "25.00", false)

	_, err := f.svc.DeactivateAccount(t.Context(), f.schema, f.tenantID, f.revenueID)
	require.NoError(t, err)

	_, err = f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate:   date(2026, 1, 12),
		Description: "to inactive",
		UserID:      f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.RequireFromString("5")},
			{AccountID: f.revenueID, CreditAmount: decimal.RequireFromString("5")},
		},
	})
	require.ErrorIs(t, err, ErrInvalidInput)
	require.Error(t, f.post(t, e.ID), "draft on deactivated account must not post")
}

func TestUpdateAccountCannotReactivateOrUndoDeactivation(t *testing.T) {
	f := newFinanceFixture(t)
	acc, err := f.svc.GetAccount(t.Context(), f.schema, f.tenantID, f.cashID)
	require.NoError(t, err)
	_, err = f.svc.DeactivateAccount(t.Context(), f.schema, f.tenantID, f.cashID)
	require.NoError(t, err)

	// Stale update request must not restore is_active.
	_, err = f.svc.UpdateAccount(t.Context(), f.schema, f.tenantID, f.cashID, &UpdateAccountRequest{
		Code: acc.Code, Name: "renamed", AccountType: AccountTypeAsset,
	})
	require.NoError(t, err)
	got, err := f.svc.GetAccount(t.Context(), f.schema, f.tenantID, f.cashID)
	require.NoError(t, err)
	require.False(t, got.IsActive)
	require.Equal(t, "renamed", got.Name)
}

func TestHierarchyRejectsSelfParentAndCycle(t *testing.T) {
	f := newFinanceFixture(t)
	self := f.cashID
	_, err := f.svc.UpdateAccount(t.Context(), f.schema, f.tenantID, f.cashID, &UpdateAccountRequest{
		Code: "1000", Name: "x", AccountType: AccountTypeAsset, ParentID: &self,
	})
	require.ErrorIs(t, err, ErrInvalidInput)

	child, err := f.svc.CreateAccount(t.Context(), f.schema, f.tenantID, &CreateAccountRequest{Code: "1100", Name: "child", AccountType: AccountTypeAsset, ParentID: &self})
	require.NoError(t, err)
	_, err = f.svc.UpdateAccount(t.Context(), f.schema, f.tenantID, f.cashID, &UpdateAccountRequest{
		Code: "1000", Name: "x", AccountType: AccountTypeAsset, ParentID: &child.ID,
	})
	require.ErrorIs(t, err, ErrInvalidInput)
}

func TestBaseCurrencyReadFromSettingsInsideTransaction(t *testing.T) {
	f := newFinanceFixture(t)
	_, err := f.svc.UpdateDefaultCurrency(t.Context(), f.schema, f.tenantID, f.ownerID, "USD")
	require.NoError(t, err)
	e, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate:   date(2026, 1, 10),
		Description: "base",
		UserID:      f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.RequireFromString("5")},
			{AccountID: f.revenueID, CreditAmount: decimal.RequireFromString("5")},
		},
	})
	require.NoError(t, err)
	require.Equal(t, "USD", e.Lines[0].Currency)
	stored, err := f.svc.GetJournalEntry(t.Context(), f.schema, f.tenantID, f.ownerID, e.ID)
	require.NoError(t, err)
	for _, l := range stored.Lines {
		require.Equal(t, "USD", l.Currency)
		require.True(t, l.ExchangeRate.Equal(decimal.NewFromInt(1)))
	}
}
