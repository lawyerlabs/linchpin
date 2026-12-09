//go:build integration

package accounting

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// seedDocument inserts a matter-bound core document and links it to entryID as evidence.
func (f *financeFixture) seedDocument(t *testing.T, entryID, docType, lifecycle, review string) string {
	t.Helper()
	docID, matterID := uuid.NewString(), f.seedMatter(t, false)
	_, err := f.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.documents
		(id, tenant_id, entity_type, entity_id, document_type, file_name, content_type, file_size, storage_key, review_status, uploaded_by, lifecycle_status)
		VALUES ($1,$2,'matter',$3,$4,'f.pdf','application/pdf',1,$5,$6,$7,$8)`, f.schema),
		docID, f.tenantID, matterID, docType, "k-"+docID, review, f.ownerID, lifecycle)
	require.NoError(t, err)
	_, err = f.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.finance_journal_evidence
		(tenant_id, matter_id, journal_entry_id, document_id, linked_by) VALUES ($1,$2,$3,$4,$5)`, f.schema),
		f.tenantID, matterID, entryID, docID, f.ownerID)
	require.NoError(t, err)
	return docID
}

func (f *financeFixture) setLockDate(t *testing.T, d time.Time) {
	t.Helper()
	_, err := f.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.finance_settings (tenant_id, period_lock_date)
		VALUES ($1,$2) ON CONFLICT (tenant_id) DO UPDATE SET period_lock_date = EXCLUDED.period_lock_date`, f.schema),
		f.tenantID, d)
	require.NoError(t, err)
}

func TestFinanceReversalIsAtomicAndNumbersAreUnique(t *testing.T) {
	f := newFinanceFixture(t)
	e1 := f.draft(t, date(2026, 1, 10), "100.00", false)
	e2 := f.draft(t, date(2026, 1, 11), "50.00", false)
	require.NotEqual(t, e1.EntryNumber, e2.EntryNumber)
	require.NoError(t, f.post(t, e1.ID))

	rev, err := f.svc.VoidJournalEntryAt(t.Context(), f.schema, f.tenantID, e1.ID, f.ownerID, "error", date(2026, 1, 12))
	require.NoError(t, err)
	require.Equal(t, StatusPosted, rev.Status)
	require.Equal(t, StatusVoided, f.entryStatus(t, e1.ID))

	// Reversal lines swap debit and credit on the same accounts.
	require.Len(t, rev.Lines, 2)
	for _, l := range rev.Lines {
		if l.AccountID == f.cashID {
			require.True(t, l.CreditAmount.Equal(decimal.RequireFromString("100.00")))
		}
	}

	// A second void of the same entry must not create another reversal.
	_, err = f.svc.VoidJournalEntryAt(t.Context(), f.schema, f.tenantID, e1.ID, f.ownerID, "again", date(2026, 1, 12))
	require.ErrorIs(t, err, ErrStateConflict)
}

func TestFinanceConcurrentDraftsGetUniqueNumbers(t *testing.T) {
	f := newFinanceFixture(t)
	const n = 8
	var wg sync.WaitGroup
	numbers := make([]string, n)
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
				EntryDate: date(2026, 1, 10), Description: "race", UserID: f.ownerID,
				Lines: []CreateJournalEntryLineReq{
					{AccountID: f.cashID, DebitAmount: decimal.NewFromInt(1)},
					{AccountID: f.revenueID, CreditAmount: decimal.NewFromInt(1)},
				},
			})
			errs[i] = err
			if e != nil {
				numbers[i] = e.EntryNumber
			}
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for i := range n {
		require.NoError(t, errs[i])
		require.False(t, seen[numbers[i]], "duplicate entry number %s", numbers[i])
		seen[numbers[i]] = true
	}
}

func TestFinancePeriodLockBlocksCreatePostAndVoid(t *testing.T) {
	f := newFinanceFixture(t)
	posted := f.draft(t, date(2026, 1, 10), "100.00", false)
	require.NoError(t, f.post(t, posted.ID))
	draft := f.draft(t, date(2026, 1, 20), "10.00", false)

	// Created before the lock is set; posting it after the lock must fail.
	early := f.draft(t, date(2026, 1, 5), "10.00", false)
	f.setLockDate(t, date(2026, 1, 15))

	// Create on or before the lock date is refused.
	_, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate: date(2026, 1, 15), Description: "locked", UserID: f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.NewFromInt(1)},
			{AccountID: f.revenueID, CreditAmount: decimal.NewFromInt(1)},
		},
	})
	require.ErrorIs(t, err, ErrPeriodLocked)

	// Posting a draft dated before the lock date is refused; a later draft still posts.
	require.ErrorIs(t, f.post(t, early.ID), ErrPeriodLocked)
	require.Equal(t, StatusDraft, f.entryStatus(t, early.ID))
	require.NoError(t, f.post(t, draft.ID))

	// Voiding a posted entry on or before the lock date is refused, and so is a reversal dated into it.
	_, err = f.svc.VoidJournalEntryAt(t.Context(), f.schema, f.tenantID, posted.ID, f.ownerID, "x", date(2026, 2, 1))
	require.ErrorIs(t, err, ErrPeriodLocked)
	_, err = f.svc.VoidJournalEntryAt(t.Context(), f.schema, f.tenantID, draft.ID, f.ownerID, "x", date(2026, 1, 15))
	require.ErrorIs(t, err, ErrPeriodLocked)
}

func TestFinancePeriodLockAppliesToTemplateGeneration(t *testing.T) {
	f := newFinanceFixture(t)
	tpl, err := f.svc.CreateJournalEntryTemplate(t.Context(), f.schema, f.tenantID, &CreateJournalEntryTemplateRequest{
		Name: "monthly", Description: "rent", Frequency: JournalEntryTemplateFrequencyMonthly,
		StartDate: ptrTime(date(2026, 1, 1)), NextGenerationDate: ptrTime(date(2026, 1, 1)),
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.NewFromInt(5)},
			{AccountID: f.revenueID, CreditAmount: decimal.NewFromInt(5)},
		},
		UserID: f.ownerID,
	})
	require.NoError(t, err)
	f.setLockDate(t, date(2026, 1, 31))

	_, err = f.svc.ApplyJournalEntryTemplate(t.Context(), f.schema, f.tenantID, tpl.ID,
		&ApplyJournalEntryTemplateRequest{EntryDate: date(2026, 1, 10), Post: true, UserID: f.ownerID})
	require.ErrorIs(t, err, ErrPeriodLocked)

	_, err = f.svc.GenerateJournalEntryTemplate(t.Context(), f.schema, f.tenantID, tpl.ID,
		&GenerateJournalEntryTemplateRequest{EntryDate: ptrTime(date(2026, 1, 20)), Post: true, UserID: f.ownerID})
	require.ErrorIs(t, err, ErrPeriodLocked)
}

func TestFinanceEvidenceGatesPosting(t *testing.T) {
	f := newFinanceFixture(t)

	// Required evidence with no link is refused.
	missing := f.draft(t, date(2026, 1, 10), "100.00", true)
	require.ErrorIs(t, f.post(t, missing.ID), ErrEvidenceNotApproved)
	require.Equal(t, StatusDraft, f.entryStatus(t, missing.ID))

	// An approved, active supporting document allows posting.
	ok := f.draft(t, date(2026, 1, 11), "100.00", true)
	f.seedDocument(t, ok.ID, "supporting_document", "ACTIVE", "APPROVED")
	require.NoError(t, f.post(t, ok.ID))

	// A pending or restricted (non-ACTIVE) document is refused even when evidence is optional.
	for _, tc := range []struct{ name, docType, lifecycle, review string }{
		{"pending", "supporting_document", "ACTIVE", "PENDING"},
		{"superseded", "supporting_document", "SUPERSEDED", "APPROVED"},
		{"wrong type", "engagement_letter", "ACTIVE", "APPROVED"},
	} {
		e := f.draft(t, date(2026, 1, 12), "10.00", false)
		f.seedDocument(t, e.ID, tc.docType, tc.lifecycle, tc.review)
		require.ErrorIs(t, f.post(t, e.ID), ErrEvidenceNotApproved, tc.name)
		require.Equal(t, StatusDraft, f.entryStatus(t, e.ID), tc.name)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
