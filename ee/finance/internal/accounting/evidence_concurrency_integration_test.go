//go:build integration

package accounting

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const evidenceWait = 15 * time.Second

// holdEntryForUpdate opens a transaction that takes the journal entry row UPDATE, the lock
// PostJournalEntry and attach/detach both take. It returns the transaction and its backend PID.
func holdEntryForUpdate(t *testing.T, f *financeFixture, entryID string) (pgx.Tx, int) {
	t.Helper()
	tx, err := f.pool.Begin(t.Context())
	require.NoError(t, err)
	var pid int
	require.NoError(t, tx.QueryRow(t.Context(), `SELECT pg_backend_pid()`).Scan(&pid))
	_, err = tx.Exec(t.Context(), fmt.Sprintf(`SELECT 1 FROM %s.journal_entries WHERE id=$1 FOR UPDATE`, f.schema), entryID)
	require.NoError(t, err)
	return tx, pid
}

// waitBlockedBy polls until a backend in this database waits on a lock held by holderPID.
func waitBlockedBy(t *testing.T, f *financeFixture, holderPID int) {
	t.Helper()
	deadline := time.Now().Add(evidenceWait)
	for time.Now().Before(deadline) {
		var n int
		require.NoError(t, f.pool.QueryRow(t.Context(),
			`SELECT count(*) FROM pg_stat_activity
			 WHERE datname = current_database() AND wait_event_type = 'Lock' AND $1 = ANY(pg_blocking_pids(pid))`,
			holderPID).Scan(&n))
		if n > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("operation never blocked on holder pid %d", holderPID)
}

// awaitEvidenceResult bounds a wait on a concurrent operation so a regression fails instead of hanging.
func awaitEvidenceResult[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(evidenceWait):
		t.Fatal("operation did not finish after the holder released")
	}
	var zero T
	return zero
}

// assertEvidencePending fails if a queued operation finished while the holder still held the entry.
func assertEvidencePending[T any](t *testing.T, ch <-chan T) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("operation finished while the entry lock was held")
	default:
	}
}

// linkCount returns the number of evidence links on an entry, read from the table directly.
func (f *financeFixture) linkCount(t *testing.T, entryID string) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(t.Context(), fmt.Sprintf(
		`SELECT count(*) FROM %s.finance_journal_evidence WHERE journal_entry_id=$1`, f.schema), entryID).Scan(&n))
	return n
}

// seedDocumentOnly inserts an unlinked matter-bound document and returns its ID.
func (f *financeFixture) seedDocumentOnly(t *testing.T, matterID, docType, lifecycle, review string) string {
	t.Helper()
	docID := uuid.NewString()
	_, err := f.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.documents
		(id, tenant_id, entity_type, entity_id, document_type, file_name, content_type, file_size, storage_key, review_status, uploaded_by, lifecycle_status)
		VALUES ($1,$2,'matter',$3,$4,'f.pdf','application/pdf',1,$5,$6,$7,$8)`, f.schema),
		docID, f.tenantID, matterID, docType, "k-"+docID, review, f.ownerID, lifecycle)
	require.NoError(t, err)
	return docID
}

// TestAttachEvidenceQueuesBehindPostAndRefusesAfterPostCommits proves an attach queued behind an
// in-flight post waits on the entry lock, and once the post commits it is refused with ErrStateConflict
// and no link is written. The holder is a real post's entry lock, held manually on its own backend.
func TestAttachEvidenceQueuesBehindPostAndRefusesAfterPostCommits(t *testing.T) {
	f := newFinanceFixture(t)
	matterID := f.seedMatter(t, false)
	docID := f.seedDocumentOnly(t, matterID, "supporting_document", "ACTIVE", "APPROVED")
	entry := f.draft(t, date(2026, 1, 10), "100.00", false)

	holder, pid := holdEntryForUpdate(t, f, entry.ID)
	attachErr := make(chan error, 1)
	go func() {
		_, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID, docID)
		attachErr <- err
	}()
	waitBlockedBy(t, f, pid)
	assertEvidencePending(t, attachErr)

	// The post commits the posted status while holding the same entry lock, then releases it.
	_, err := holder.Exec(t.Context(), fmt.Sprintf(`UPDATE %s.journal_entries SET status='POSTED' WHERE id=$1`, f.schema), entry.ID)
	require.NoError(t, err)
	require.NoError(t, holder.Commit(t.Context()))

	require.ErrorIs(t, awaitEvidenceResult(t, attachErr), ErrStateConflict)
	require.Equal(t, 0, f.linkCount(t, entry.ID), "no link may be written after the entry posted")
	require.Equal(t, StatusPosted, f.entryStatus(t, entry.ID))
}

// TestDetachEvidenceQueuesBehindPostAndLeavesLinkAfterPost proves a detach queued behind a post
// cannot remove the link the post already validated: it waits, then is refused, and the link remains.
func TestDetachEvidenceQueuesBehindPostAndLeavesLinkAfterPost(t *testing.T) {
	f := newFinanceFixture(t)
	matterID := f.seedMatter(t, false)
	docID := f.seedDocumentOnly(t, matterID, "supporting_document", "ACTIVE", "APPROVED")
	entry := f.draft(t, date(2026, 1, 10), "100.00", true)
	_, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID, docID)
	require.NoError(t, err)

	holder, pid := holdEntryForUpdate(t, f, entry.ID)
	detachErr := make(chan error, 1)
	go func() {
		detachErr <- f.svc.DetachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID, docID)
	}()
	waitBlockedBy(t, f, pid)
	assertEvidencePending(t, detachErr)

	_, err = holder.Exec(t.Context(), fmt.Sprintf(`UPDATE %s.journal_entries SET status='POSTED' WHERE id=$1`, f.schema), entry.ID)
	require.NoError(t, err)
	require.NoError(t, holder.Commit(t.Context()))

	require.ErrorIs(t, awaitEvidenceResult(t, detachErr), ErrStateConflict)
	require.Equal(t, 1, f.linkCount(t, entry.ID), "a posted entry must keep its evidence link")
}

// TestAttachEvidenceRefusesUnapprovedDocumentBeforeInsert proves review status and type are checked
// at attach, not only at post, so a pending or wrong-type document never becomes a link.
func TestAttachEvidenceRefusesUnapprovedDocumentBeforeInsert(t *testing.T) {
	f := newFinanceFixture(t)
	matterID := f.seedMatter(t, false)
	entry := f.draft(t, date(2026, 1, 10), "100.00", false)

	for _, tc := range []struct{ name, docType, lifecycle, review string }{
		{"pending review", "supporting_document", "ACTIVE", "PENDING"},
		{"wrong type", "engagement_letter", "ACTIVE", "APPROVED"},
		{"archived", "supporting_document", "ARCHIVED", "APPROVED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			docID := f.seedDocumentOnly(t, matterID, tc.docType, tc.lifecycle, tc.review)
			_, err := f.svc.AttachEvidence(t.Context(), f.schema, f.tenantID, f.ownerID, entry.ID, docID)
			require.Error(t, err)
			require.Equal(t, 0, f.linkCount(t, entry.ID))
		})
	}
}
