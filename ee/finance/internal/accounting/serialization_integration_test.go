//go:build integration

package accounting

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

const serializationWait = 15 * time.Second

// holdSettings opens a transaction that takes the finance_settings row with the given strength and
// returns it with its backend PID. SHARE matches what a write path takes (lockPeriod); UPDATE matches
// a close or currency change. The caller commits or rolls back.
func holdSettings(t *testing.T, f *financeFixture, strength string) (pgx.Tx, int) {
	t.Helper()
	tx, err := f.pool.Begin(t.Context())
	require.NoError(t, err)
	var pid int
	require.NoError(t, tx.QueryRow(t.Context(), `SELECT pg_backend_pid()`).Scan(&pid))
	_, err = tx.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.finance_settings (tenant_id) VALUES ($1) ON CONFLICT (tenant_id) DO NOTHING`, f.schema), f.tenantID)
	require.NoError(t, err)
	_, err = tx.Exec(t.Context(), fmt.Sprintf(`SELECT 1 FROM %s.finance_settings WHERE tenant_id=$1 FOR `+strength, f.schema), f.tenantID)
	require.NoError(t, err)
	return tx, pid
}

// waitBlockedOn polls until a backend in this database is blocked by holderPID. Scoping to the holder
// PID means unrelated lock waiters, in this or other databases, cannot satisfy the wait.
func waitBlockedOn(t *testing.T, f *financeFixture, holderPID int) {
	t.Helper()
	deadline := time.Now().Add(serializationWait)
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
	t.Fatalf("second operation never blocked on holder pid %d", holderPID)
}

// awaitResult waits for an operation result with a bound, so a regression fails instead of hanging.
func awaitResult[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(serializationWait):
		t.Fatal("operation did not finish after the holder released")
	}
	var zero T
	return zero
}

// assertStillPending fails if the queued operation already finished while the holder still holds the lock.
func assertStillPending[T any](t *testing.T, ch <-chan T) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("operation finished while the holder still held the lock")
	default:
	}
}

// TestFinanceCloseQueuesBehindSharedSettingsLock proves a period close waits while another transaction
// holds the settings row FOR SHARE (the lock a write path takes), and proceeds only after release.
// The holder is a manual lock, not a real post; the post path itself is covered by the other tests.
func TestFinanceCloseQueuesBehindSharedSettingsLock(t *testing.T) {
	f := newFinanceFixture(t)
	holder, pid := holdSettings(t, f, "SHARE")

	closeErr := make(chan error, 1)
	go func() {
		_, err := f.svc.ClosePeriod(t.Context(), f.schema, f.tenantID, f.ownerID, date(2026, 1, 31), "")
		closeErr <- err
	}()
	waitBlockedOn(t, f, pid)
	assertStillPending(t, closeErr)

	require.NoError(t, holder.Commit(t.Context()))
	require.NoError(t, awaitResult(t, closeErr))
}

// TestFinancePostQueuedBehindCloseIsRefusedForLockedDate proves a write queued behind an in-flight
// close (holding UPDATE) waits, then is refused once the close commits, because its date is now locked.
func TestFinancePostQueuedBehindCloseIsRefusedForLockedDate(t *testing.T) {
	f := newFinanceFixture(t)
	e := f.draft(t, date(2026, 1, 10), "100.00", false)
	holder, pid := holdSettings(t, f, "UPDATE")

	postErr := make(chan error, 1)
	go func() { postErr <- f.post(t, e.ID) }()
	waitBlockedOn(t, f, pid)
	assertStillPending(t, postErr)

	_, err := holder.Exec(t.Context(), fmt.Sprintf(`UPDATE %s.finance_settings SET period_lock_date=$2 WHERE tenant_id=$1`, f.schema),
		f.tenantID, date(2026, 1, 31))
	require.NoError(t, err)
	require.NoError(t, holder.Commit(t.Context()))

	require.ErrorIs(t, awaitResult(t, postErr), ErrPeriodLocked)
	require.Equal(t, StatusDraft, f.entryStatus(t, e.ID))
}

// TestFinanceCurrencyChangeQueuesBehindFirstEntryAndRefuses proves a currency change waits behind an
// in-flight first entry (which writes its row while holding FOR SHARE), then sees the committed entry
// and refuses. The entry row is inserted directly; the real entry path is covered by the next test.
func TestFinanceCurrencyChangeQueuesBehindFirstEntryAndRefuses(t *testing.T) {
	f := newFinanceFixture(t)
	holder, pid := holdSettings(t, f, "SHARE")

	changeErr := make(chan error, 1)
	go func() {
		_, err := f.svc.UpdateDefaultCurrency(t.Context(), f.schema, f.tenantID, f.ownerID, "USD")
		changeErr <- err
	}()
	waitBlockedOn(t, f, pid)
	assertStillPending(t, changeErr)

	_, err := holder.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %s.journal_entries
		(id, tenant_id, entry_date, description, status, entry_number, created_by)
		VALUES (gen_random_uuid(), $1, '2026-01-10', 'first', 'DRAFT', 'JE-FIRST', $2)`, f.schema), f.tenantID, f.ownerID)
	require.NoError(t, err)
	require.NoError(t, holder.Commit(t.Context()))

	require.ErrorIs(t, awaitResult(t, changeErr), ErrStateConflict)
}

// TestFinanceFirstEntryQueuedBehindCurrencyChangeUsesNewCurrency proves the opposite order with a real
// entry: a currency change holding UPDATE makes a concurrent CreateJournalEntry wait, the change
// commits, and the entry then sees the new currency.
func TestFinanceFirstEntryQueuedBehindCurrencyChangeUsesNewCurrency(t *testing.T) {
	f := newFinanceFixture(t)
	holder, pid := holdSettings(t, f, "UPDATE")

	entryErr := make(chan error, 1)
	go func() {
		_, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
			EntryDate:   date(2026, 1, 10),
			Description: "first",
			UserID:      f.ownerID,
			Lines: []CreateJournalEntryLineReq{
				{AccountID: f.cashID, DebitAmount: decimal.NewFromInt(1)},
				{AccountID: f.revenueID, CreditAmount: decimal.NewFromInt(1)},
			},
		})
		entryErr <- err
	}()
	waitBlockedOn(t, f, pid)
	assertStillPending(t, entryErr)

	_, err := holder.Exec(t.Context(), fmt.Sprintf(`UPDATE %s.finance_settings SET default_currency='USD' WHERE tenant_id=$1`, f.schema), f.tenantID)
	require.NoError(t, err)
	require.NoError(t, holder.Commit(t.Context()))

	require.NoError(t, awaitResult(t, entryErr))
	st, err := f.svc.GetSettings(t.Context(), f.schema, f.tenantID)
	require.NoError(t, err)
	require.Equal(t, "USD", st.DefaultCurrency)
}

// TestFinanceUpdateDefaultCurrencyRefusesAfterEntryCommits is the sequential baseline: once any entry
// exists, the currency is locked for the tenant.
func TestFinanceUpdateDefaultCurrencyRefusesAfterEntryCommits(t *testing.T) {
	f := newFinanceFixture(t)
	f.draft(t, date(2026, 1, 10), "100.00", false)
	_, err := f.svc.UpdateDefaultCurrency(t.Context(), f.schema, f.tenantID, f.ownerID, "USD")
	require.ErrorIs(t, err, ErrStateConflict)
}
