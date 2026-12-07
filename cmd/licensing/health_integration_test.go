//go:build integration

package main

import (
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestHealthReportsTheStore(t *testing.T) {
	// Own pool: the shared test pool must stay open for other tests.
	pool, err := pgxpool.NewWithConfig(t.Context(), testutil.SetupTestDB(t).Config())
	require.NoError(t, err)
	a := authority{db: pool}
	w := httptest.NewRecorder()
	a.health(w, httptest.NewRequest("GET", "/health", nil))
	require.Equal(t, 200, w.Code)
	pool.Close()
	w = httptest.NewRecorder()
	a.health(w, httptest.NewRequest("GET", "/health", nil))
	require.Equal(t, 503, w.Code)
}
