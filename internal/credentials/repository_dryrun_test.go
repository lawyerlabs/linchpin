package credentials

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lawyerlabs/linchpin/internal/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type dryRunConnPool struct{}

func (dryRunConnPool) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, errors.New("dry run")
}
func (dryRunConnPool) ExecContext(context.Context, string, ...interface{}) (sql.Result, error) {
	return nil, errors.New("dry run")
}
func (dryRunConnPool) QueryContext(context.Context, string, ...interface{}) (*sql.Rows, error) {
	return nil, errors.New("dry run")
}
func (dryRunConnPool) QueryRowContext(context.Context, string, ...interface{}) *sql.Row { return nil }
func (dryRunConnPool) BeginTx(context.Context, *sql.TxOptions) (gorm.ConnPool, error) {
	return &dryRunTx{}, nil
}

type dryRunTx struct{ dryRunConnPool }

func (*dryRunTx) Commit() error   { return nil }
func (*dryRunTx) Rollback() error { return nil }

// dryRunDB records SQL without a database. failOn names the callback kinds that add an error,
// and rows sets RowsAffected for queries and deletes.
func dryRunDB(t *testing.T, failOn string, rows int64, statements *[]string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: dryRunConnPool{}}), &gorm.Config{
		DisableAutomaticPing: true, DryRun: true, Logger: logger.Default.LogMode(logger.Silent), SkipDefaultTransaction: true,
	})
	require.NoError(t, err)
	record := func(tx *gorm.DB) {
		*statements = append(*statements, tx.Statement.SQL.String())
		tx.RowsAffected = rows
	}
	fail := func(tx *gorm.DB) { tx.AddError(errBoom) }
	callbacks := db.Callback()
	require.NoError(t, callbacks.Query().After("gorm:query").Register("test:query", record))
	require.NoError(t, callbacks.Create().After("gorm:create").Register("test:create", record))
	require.NoError(t, callbacks.Update().After("gorm:update").Register("test:update", record))
	require.NoError(t, callbacks.Delete().After("gorm:delete").Register("test:delete", record))
	for _, kind := range strings.Split(failOn, ",") {
		switch kind {
		case "query":
			require.NoError(t, callbacks.Query().Before("gorm:query").Register("test:fail", fail))
		case "create":
			require.NoError(t, callbacks.Create().Before("gorm:create").Register("test:fail", fail))
		case "update":
			require.NoError(t, callbacks.Update().Before("gorm:update").Register("test:fail", fail))
		case "delete":
			require.NoError(t, callbacks.Delete().Before("gorm:delete").Register("test:fail", fail))
		}
	}
	return db
}

func TestGORMRepositoryDryRun(t *testing.T) {
	ctx := context.Background()
	var sqls []string
	repo := NewGORMRepository(dryRunDB(t, "", 1, &sqls))
	now := time.Now()

	_, err := repo.GetDataKey(ctx, "tenant-1")
	require.NoError(t, err)
	require.NoError(t, repo.CreateDataKey(ctx, &models.TenantDataKey{TenantID: "tenant-1"}))
	_, err = repo.ListDataKeys(ctx)
	require.NoError(t, err)
	require.NoError(t, repo.UpdateDataKey(ctx, &models.TenantDataKey{TenantID: "tenant-1", MasterKeyVersion: 2, UpdatedAt: now}))
	_, err = repo.ListCredentials(ctx, "tenant-1")
	require.NoError(t, err)
	require.NoError(t, repo.UpsertCredentials(ctx, []models.TenantCredential{{TenantID: "tenant-1", Provider: "ai", Field: "api_key"}}))
	removed, err := repo.DeleteProvider(ctx, "tenant-1", "ai")
	require.NoError(t, err)
	require.EqualValues(t, 1, removed)
	_, err = repo.ListAcknowledgements(ctx, "tenant-1")
	require.NoError(t, err)
	require.NoError(t, repo.UpsertAcknowledgement(ctx, &models.TenantProviderAcknowledgement{TenantID: "tenant-1", Provider: "ai"}))
	removed, err = repo.DeleteAcknowledgement(ctx, "tenant-1", "ai")
	require.NoError(t, err)
	require.EqualValues(t, 1, removed)
	require.NoError(t, repo.InsertCallAudit(ctx, &models.ProviderCallAudit{ID: "00000000-0000-0000-0000-000000000001", TenantID: "tenant-1"}))
	_, err = repo.ListAssignments(ctx, "tenant-1")
	require.NoError(t, err)
	_, err = repo.GetAssignment(ctx, "tenant-1", "finance")
	require.NoError(t, err)
	require.NoError(t, repo.UpsertAssignment(ctx, &models.AgentModelAssignment{TenantID: "tenant-1", AgentID: "finance", Provider: "ai"}))
	removed, err = repo.DeleteAssignment(ctx, "tenant-1", "finance")
	require.NoError(t, err)
	require.EqualValues(t, 1, removed)

	joined := strings.Join(sqls, "\n")
	require.Contains(t, joined, `ON CONFLICT DO NOTHING`)
	require.Contains(t, joined, `ON CONFLICT ("tenant_id","provider","field") DO UPDATE SET "ciphertext"="excluded"."ciphertext"`)
	require.Contains(t, joined, `ON CONFLICT ("tenant_id","provider") DO UPDATE SET "acknowledged_by"="excluded"."acknowledged_by"`)
	require.Contains(t, joined, `DELETE FROM "tenant_credentials" WHERE tenant_id = $1 AND provider = $2`)
	require.Contains(t, joined, `ON CONFLICT ("tenant_id","agent_id") DO UPDATE SET "provider"="excluded"."provider"`)
}

func TestGORMRepositoryDryRunNotFound(t *testing.T) {
	var sqls []string
	db := dryRunDB(t, "", 0, &sqls)
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:not-found", func(tx *gorm.DB) {
		tx.AddError(gorm.ErrRecordNotFound)
	}))
	_, err := NewGORMRepository(db).GetDataKey(context.Background(), "tenant-1")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestGORMRepositoryDryRunErrors(t *testing.T) {
	ctx := context.Background()
	var sqls []string
	repo := NewGORMRepository(dryRunDB(t, "query,create,update,delete", 0, &sqls))

	_, err := repo.GetDataKey(ctx, "tenant-1")
	require.ErrorIs(t, err, errBoom)
	require.ErrorIs(t, repo.CreateDataKey(ctx, &models.TenantDataKey{}), errBoom)
	_, err = repo.ListDataKeys(ctx)
	require.ErrorIs(t, err, errBoom)
	require.ErrorIs(t, repo.UpdateDataKey(ctx, &models.TenantDataKey{TenantID: "t"}), errBoom)
	_, err = repo.ListCredentials(ctx, "tenant-1")
	require.ErrorIs(t, err, errBoom)
	require.ErrorIs(t, repo.UpsertCredentials(ctx, []models.TenantCredential{{}}), errBoom)
	_, err = repo.DeleteProvider(ctx, "tenant-1", "ai")
	require.ErrorIs(t, err, errBoom)
	_, err = repo.ListAcknowledgements(ctx, "tenant-1")
	require.ErrorIs(t, err, errBoom)
	require.ErrorIs(t, repo.UpsertAcknowledgement(ctx, &models.TenantProviderAcknowledgement{}), errBoom)
	_, err = repo.DeleteAcknowledgement(ctx, "tenant-1", "ai")
	require.ErrorIs(t, err, errBoom)
	require.ErrorIs(t, repo.InsertCallAudit(ctx, &models.ProviderCallAudit{}), errBoom)
	_, err = repo.ListAssignments(ctx, "tenant-1")
	require.ErrorIs(t, err, errBoom)
	_, err = repo.GetAssignment(ctx, "tenant-1", "finance")
	require.ErrorIs(t, err, errBoom)
	require.ErrorIs(t, repo.UpsertAssignment(ctx, &models.AgentModelAssignment{}), errBoom)
	_, err = repo.DeleteAssignment(ctx, "tenant-1", "finance")
	require.ErrorIs(t, err, errBoom)
}

func TestGORMRepositoryWithoutDatabase(t *testing.T) {
	ctx := context.Background()
	var repo *GORMRepository
	_, err := repo.GetDataKey(ctx, "t")
	require.ErrorContains(t, err, "not configured")
	require.Error(t, repo.CreateDataKey(ctx, nil))
	_, err = repo.ListDataKeys(ctx)
	require.Error(t, err)
	require.Error(t, repo.UpdateDataKey(ctx, nil))
	_, err = repo.ListCredentials(ctx, "t")
	require.Error(t, err)
	require.Error(t, repo.UpsertCredentials(ctx, nil))
	_, err = repo.DeleteProvider(ctx, "t", "p")
	require.Error(t, err)
	_, err = repo.ListAcknowledgements(ctx, "t")
	require.Error(t, err)
	require.Error(t, repo.UpsertAcknowledgement(ctx, nil))
	_, err = repo.DeleteAcknowledgement(ctx, "t", "p")
	require.Error(t, err)
	require.Error(t, repo.InsertCallAudit(ctx, nil))
	_, err = repo.ListAssignments(ctx, "t")
	require.Error(t, err)
	_, err = repo.GetAssignment(ctx, "t", "a")
	require.Error(t, err)
	require.Error(t, repo.UpsertAssignment(ctx, nil))
	_, err = repo.DeleteAssignment(ctx, "t", "a")
	require.Error(t, err)
}
