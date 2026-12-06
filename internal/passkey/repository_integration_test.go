//go:build integration

package passkey_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/passkey"
	"github.com/lawyerlabs/linchpin/internal/passkey/passkeytest"
	"github.com/lawyerlabs/linchpin/internal/testutil"
)

func TestGORMRepositoryPasskeyLifecycle(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	store := passkey.NewGORMRepository(db)
	svc := newService(t, store)

	userID := testutil.CreateTestUser(t, pool, "passkey-"+uuid.NewString()[:8]+"@example.com")
	user := passkey.User{ID: userID, Email: "passkey@example.com", Name: "Passkey User"}
	auth := passkeytest.New(origin)

	summary := enroll(t, svc, user, auth)

	// Concurrent finishes on one ceremony across pooled connections: exactly one wins.
	options, token, err := svc.BeginLogin(ctx)
	require.NoError(t, err)
	body, err := auth.Get(options)
	require.NoError(t, err)
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if id, err := svc.FinishLogin(ctx, token, body); err == nil && id == userID {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), wins.Load())

	list, err := svc.List(ctx, userID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.NotNil(t, list[0].LastUsedAt)

	// Duplicate credential IDs are rejected by the unique index.
	stored, err := store.ListCredentials(ctx, userID)
	require.NoError(t, err)
	dup := stored[0]
	dup.ID = uuid.NewString()
	require.ErrorIs(t, store.CreateCredential(ctx, &dup, passkey.MaxPasskeysPerUser), passkey.ErrDuplicate)

	// Cross-user delete is a not-found; owner delete revokes login.
	require.ErrorIs(t, svc.Delete(ctx, uuid.NewString(), summary.ID), passkey.ErrNotFound)
	require.NoError(t, svc.Delete(ctx, userID, summary.ID))
	_, err = login(svc, auth)
	require.ErrorIs(t, err, passkey.ErrVerification)

	// A new enrollment begin supersedes the user's earlier pending one.
	_, first, err := svc.BeginRegistration(ctx, user)
	require.NoError(t, err)
	options2, second, err := svc.BeginRegistration(ctx, user)
	require.NoError(t, err)
	created, err := auth.Create(options2)
	require.NoError(t, err)
	_, err = svc.FinishRegistration(ctx, user, first, created, "")
	require.ErrorIs(t, err, passkey.ErrVerification)
	_, err = svc.FinishRegistration(ctx, user, second, created, "Phone")
	require.NoError(t, err)

	// Deleting the user cascades to credentials and pending ceremonies.
	_, _, err = svc.BeginRegistration(ctx, user)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `DELETE FROM public.users WHERE id = $1`, userID)
	require.NoError(t, err)
	var remaining int
	require.NoError(t, pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM passkey_credentials WHERE user_id = $1) + (SELECT count(*) FROM passkey_ceremonies WHERE user_id = $1)`, userID).Scan(&remaining))
	require.Zero(t, remaining)
}
