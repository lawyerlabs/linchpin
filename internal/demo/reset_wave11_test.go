package demo

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// Replaces the removed acquireResetConn seam test. Reset runs one GORM transaction on a pooled connection,
// so a reset on a closed MaxConns=1 pool must fail fast with an error instead of hanging.
func TestWave11NewResetRepositoryWithPoolFailsFastOnClosedPool(t *testing.T) {
	config, err := pgxpool.ParseConfig("postgres://linchpin:linchpin@127.0.0.1:1/linchpin?sslmode=disable")
	require.NoError(t, err)
	config.MinConns = 0
	config.MaxConns = 1
	config.HealthCheckPeriod = time.Hour
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	require.NoError(t, err)
	pool.Close()

	repository, err := NewResetRepositoryFromPool(context.Background(), pool)
	if err != nil {
		require.ErrorContains(t, err, "create demo reset ORM repository")
		return
	}
	require.NotNil(t, repository)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err = repository.ResetDemoData(ctx, []ResetUser{{Number: 1, Email: "demo@example.com", Slug: "demo", Schema: "tenant_demo"}}, "SELECT 1")
	require.Error(t, err)
}
