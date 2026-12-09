//go:build integration

package accounting

import (
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/stretchr/testify/require"
)

// restrictedPostedEntry posts an entry whose evidence sits on a restricted matter.
func (f *financeFixture) restrictedPostedEntry(t *testing.T) (entryID, matterID string) {
	t.Helper()
	matterID = f.seedMatter(t, true)
	docID := f.seedMatterDocument(t, matterID)
	e := f.draft(t, date(2026, 1, 10), "100.00", false)
	_, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, e.ID, docID)
	require.NoError(t, err)
	require.NoError(t, f.post(t, e.ID))
	return e.ID, matterID
}

func TestLedgerReadsHideRestrictedMatterEntries(t *testing.T) {
	f := newFinanceFixture(t)
	entryID, matterID := f.restrictedPostedEntry(t)
	user := f.memberWithRole(t, "accountant")
	ctx, end := t.Context(), date(2026, 12, 31)

	_, err := f.svc.GetJournalEntry(ctx, f.schema, f.tenantID, user, entryID)
	require.ErrorIs(t, err, ErrNotFound)
	list, err := f.svc.ListJournalEntries(ctx, f.schema, f.tenantID, user, 100)
	require.NoError(t, err)
	require.Empty(t, list)
	_, err = f.svc.GetTrialBalance(ctx, f.schema, f.tenantID, user, end)
	require.ErrorIs(t, err, ErrReportAccess)
	_, err = f.svc.GetAccountBalance(ctx, f.schema, f.tenantID, user, f.cashID, end)
	require.ErrorIs(t, err, ErrReportAccess)
	_, err = f.svc.GetIncomeStatement(ctx, f.schema, f.tenantID, user, date(2026, 1, 1), end)
	require.ErrorIs(t, err, ErrReportAccess)
	_, err = f.svc.VoidJournalEntry(ctx, f.schema, f.tenantID, entryID, user, "nope")
	require.ErrorIs(t, err, ErrNotFound)

	// Empty actor fails closed.
	_, err = f.svc.GetTrialBalance(ctx, f.schema, f.tenantID, "", end)
	require.ErrorIs(t, err, ErrPermissionDenied)

	// A grant makes the entry and reports readable again.
	f.addMatterGrant(t, matterID, user)
	_, err = f.svc.GetJournalEntry(ctx, f.schema, f.tenantID, user, entryID)
	require.NoError(t, err)
	_, err = f.svc.GetTrialBalance(ctx, f.schema, f.tenantID, user, end)
	require.NoError(t, err)
}

func TestReversalInheritsOriginalVisibility(t *testing.T) {
	f := newFinanceFixture(t)
	entryID, _ := f.restrictedPostedEntry(t)
	rev, err := f.svc.VoidJournalEntry(t.Context(), f.schema, f.tenantID, entryID, f.ownerID, "dup")
	require.NoError(t, err)

	user := f.memberWithRole(t, "accountant")
	_, err = f.svc.GetJournalEntry(t.Context(), f.schema, f.tenantID, user, rev.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.svc.GetTrialBalance(t.Context(), f.schema, f.tenantID, user, date(2026, 12, 31))
	require.ErrorIs(t, err, ErrReportAccess)
}

func TestPostRequiresWriteOnEveryLinkedMatter(t *testing.T) {
	f := newFinanceFixture(t)
	open := f.seedMatter(t, false)
	restricted := f.seedMatter(t, true)
	e := f.draft(t, date(2026, 1, 10), "100.00", false)
	for _, m := range []string{open, restricted} {
		_, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, e.ID, f.seedMatterDocument(t, m))
		require.NoError(t, err)
	}
	user := f.memberWithRole(t, "accountant")
	f.addMatterGrant(t, restricted, user)
	// Visible now, so the failure below is the write lock on each matter, not a read miss.
	_, err := f.svc.GetJournalEntry(t.Context(), f.schema, f.tenantID, user, e.ID)
	require.NoError(t, err)
	viewer := f.memberWithRole(t, "viewer")
	f.addMatterGrant(t, restricted, viewer)
	err = f.svc.PostJournalEntry(t.Context(), f.schema, f.tenantID, e.ID, viewer, "ok")
	require.ErrorIs(t, err, contacts.ErrMatterNotFound)
	require.NoError(t, f.svc.PostJournalEntry(t.Context(), f.schema, f.tenantID, e.ID, user, "ok"))
}

func TestPostRejectsDocumentMovedOffLinkedMatter(t *testing.T) {
	f := newFinanceFixture(t)
	m1, m2 := f.seedMatter(t, false), f.seedMatter(t, false)
	docID := f.seedMatterDocument(t, m1)
	e := f.draft(t, date(2026, 1, 10), "100.00", false)
	_, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, e.ID, docID)
	require.NoError(t, err)
	_, err = f.pool.Exec(t.Context(), fmt.Sprintf(`UPDATE %s.documents SET entity_id = $1 WHERE id = $2`, f.schema), m2, docID)
	require.NoError(t, err)
	require.ErrorIs(t, f.post(t, e.ID), ErrEvidenceNotApproved)
}

func TestReopenRequiresExistingEarlierLock(t *testing.T) {
	f := newFinanceFixture(t)
	ctx := t.Context()
	_, err := f.svc.ReopenPeriod(ctx, f.schema, f.tenantID, f.ownerID, nil, "nothing closed")
	require.ErrorIs(t, err, ErrStateConflict)

	_, err = f.svc.ClosePeriod(ctx, f.schema, f.tenantID, f.ownerID, date(2026, 3, 31), "q1")
	require.NoError(t, err)
	same := date(2026, 3, 31)
	_, err = f.svc.ReopenPeriod(ctx, f.schema, f.tenantID, f.ownerID, &same, "same date")
	require.ErrorIs(t, err, ErrStateConflict)
	earlier := date(2026, 2, 28)
	_, err = f.svc.ReopenPeriod(ctx, f.schema, f.tenantID, f.ownerID, &earlier, "feb")
	require.NoError(t, err)
}

func TestReversalCannotBeVoided(t *testing.T) {
	f := newFinanceFixture(t)
	entryID, _ := f.restrictedPostedEntry(t)
	rev, err := f.svc.VoidJournalEntry(t.Context(), f.schema, f.tenantID, entryID, f.ownerID, "dup")
	require.NoError(t, err)
	_, err = f.svc.VoidJournalEntry(t.Context(), f.schema, f.tenantID, rev.ID, f.ownerID, "chain")
	require.ErrorIs(t, err, ErrStateConflict)
}

func TestNonMidnightDateOnLockDayIsRefused(t *testing.T) {
	f := newFinanceFixture(t)
	f.setLockDate(t, date(2026, 3, 31))
	_, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate:   date(2026, 3, 31).Add(15 * time.Hour),
		Description: "inside closed day",
		UserID:      f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.RequireFromString("5")},
			{AccountID: f.revenueID, CreditAmount: decimal.RequireFromString("5")},
		},
	})
	require.ErrorIs(t, err, ErrPeriodLocked)
}

func TestAttachRestrictedDocumentRevealsNothing(t *testing.T) {
	f := newFinanceFixture(t)
	matterID := f.seedMatter(t, true)
	unapproved := f.seedDocumentOnly(t, matterID, "supporting_document", "ACTIVE", "PENDING")
	e := f.draft(t, date(2026, 1, 10), "10.00", false)
	user := f.memberWithRole(t, "accountant")
	_, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, user, e.ID, unapproved)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrEvidenceNotApproved, "restricted document's review state must not leak")
}

func TestVoidRefusesInactiveAccount(t *testing.T) {
	f := newFinanceFixture(t)
	e := f.draft(t, date(2026, 1, 10), "25.00", false)
	require.NoError(t, f.post(t, e.ID))
	_, err := f.svc.DeactivateAccount(t.Context(), f.schema, f.tenantID, f.revenueID)
	require.NoError(t, err)
	_, err = f.svc.VoidJournalEntry(t.Context(), f.schema, f.tenantID, e.ID, f.ownerID, "late")
	require.ErrorIs(t, err, ErrInvalidInput)
	require.Equal(t, StatusPosted, f.entryStatus(t, e.ID))
}
