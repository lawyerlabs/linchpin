//go:build integration

package feedback

import (
	"context"
	"crypto/sha256"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
)

func TestFeedbackReceiptLifecycle(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	repo := NewRepository(db)
	userID := uuid.NewString()
	_, err = pool.Exec(ctx, "INSERT INTO public.users (id, email, password_hash, name) VALUES ($1, $2, 'unused', 'Feedback test')", userID, userID+"@example.test")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := pool.Exec(ctx, "DELETE FROM public.users WHERE id = $1", userID)
		require.NoError(t, err)
	})
	tenantID := uuid.NewString()
	_, err = pool.Exec(ctx, "INSERT INTO public.tenants (id, name, slug, schema_name) VALUES ($1, 'Feedback test', $2, $3)", tenantID, tenantID, "feedback_"+tenantID[:8])
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := pool.Exec(ctx, "DELETE FROM public.tenants WHERE id = $1", tenantID)
		require.NoError(t, err)
	})
	report := Report{ID: uuid.NewString(), TenantID: tenantID, UserID: userID}
	fingerprint := sha256.Sum256([]byte("approved text"))
	reserve := func(expected bool, hash [32]byte) deliveryReceipt {
		t.Helper()
		receipt := newReceipt(report, hash)
		created, err := repo.Reserve(ctx, &receipt)
		require.NoError(t, err)
		require.Equal(t, expected, created)
		return receipt
	}

	receipt := reserve(true, fingerprint)
	duplicate := reserve(false, fingerprint)
	require.ErrorIs(t, duplicate.result(), ErrUncertain)
	require.NoError(t, repo.Release(ctx, &receipt))
	receipt = reserve(true, fingerprint)
	require.NoError(t, repo.MarkSent(ctx, &receipt))
	require.NoError(t, repo.Release(ctx, &receipt))
	duplicate = reserve(false, fingerprint)
	require.NoError(t, duplicate.result())
	modified := reserve(false, sha256.Sum256([]byte("changed text")))
	require.ErrorIs(t, modified.result(), ErrChangedReport)
}
