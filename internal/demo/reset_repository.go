package demo

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/plugin"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

// GORMResetRepository applies demo reset persistence with ORM-backed public-row cleanup.
type GORMResetRepository struct {
	db *gorm.DB
	// tenantModules are applied to each reset firm after the seed runs. Nil or empty skips tenant migrations.
	tenantModules map[string]moduleapi.Module
}

var newGormDBFromPool = database.NewGormDBFromPool

// NewResetRepository creates an ORM-backed demo reset repository.
func NewResetRepository(db *gorm.DB) *GORMResetRepository {
	return &GORMResetRepository{db: db}
}

// NewResetRepositoryFromPool creates an ORM-backed demo reset repository from a pgx pool.
func NewResetRepositoryFromPool(ctx context.Context, pool *pgxpool.Pool) (*GORMResetRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("database pool is not configured")
	}
	db, err := newGormDBFromPool(ctx, pool)
	if err != nil {
		return nil, fmt.Errorf("create demo reset ORM repository: %w", err)
	}
	return NewResetRepository(db), nil
}

// ResetDemoData drops selected demo schemas, removes public rows, seeds, and migrates firms in one transaction.
// The transaction takes the reset advisory lock first, so concurrent resets serialize and the lock releases on
// commit or rollback. It needs a single pooled connection, so resets cannot deadlock on pool size.
func (r *GORMResetRepository) ResetDemoData(ctx context.Context, users []ResetUser, seedSQL string) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("demo reset repository is not configured")
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock($1)", ResetAdvisoryLockKey).Error; err != nil {
			return fmt.Errorf("acquire demo reset lock: %w", err)
		}
		for _, user := range users {
			if err := r.dropTenantSchema(ctx, tx.Statement.ConnPool, user.Schema); err != nil {
				return err
			}
		}
		if err := r.cleanPublicDemoPluginFixtures(tx); err != nil {
			return err
		}
		for _, user := range users {
			if err := r.cleanPublicDemoRows(tx, user); err != nil {
				return err
			}
		}
		// Raw ExecContext: gorm's Exec would rewrite ? and @ in the seed script.
		if _, err := tx.Statement.ConnPool.ExecContext(ctx, seedSQL); err != nil {
			return fmt.Errorf("seed demo data: %w", err)
		}
		for _, user := range users {
			if !user.Operator {
				continue
			}
			if err := tx.Table("users").Where("email = ?", user.Email).Update("is_instance_operator", true).Error; err != nil {
				return fmt.Errorf("make %s an instance operator: %w", user.Email, err)
			}
		}
		for _, user := range users {
			if err := database.MigrateTenantSchemaSQL(ctx, tx.Statement.ConnPool, user.Schema, r.tenantModules); err != nil {
				return fmt.Errorf("migrate tenant schema %s: %w", user.Schema, err)
			}
		}
		return nil
	})
}

func (r *GORMResetRepository) dropTenantSchema(ctx context.Context, conn gorm.ConnPool, schemaName string) error {
	quotedSchema, err := database.QuoteIdentifier(schemaName)
	if err != nil {
		return fmt.Errorf("quote tenant schema: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+quotedSchema+" CASCADE"); err != nil {
		return fmt.Errorf("drop tenant schema %s: %w", schemaName, err)
	}
	return nil
}

func (r *GORMResetRepository) cleanPublicDemoPluginFixtures(db *gorm.DB) error {
	fixturePluginFilter := db.Table("plugins").
		Select("id").
		Where("name = ? OR repository_url = ?", "demo-admin-install", plugin.DemoInstallFixtureRepositoryURL)
	if err := db.Table("tenant_plugins").
		Where("plugin_id IN (?)", fixturePluginFilter).
		Delete(&publicTenantPluginRow{}).Error; err != nil {
		return fmt.Errorf("clean demo plugin fixture tenant links: %w", err)
	}
	if err := db.Table("plugins").
		Where("name = ? OR repository_url = ?", "demo-admin-install", plugin.DemoInstallFixtureRepositoryURL).
		Delete(&publicPluginRow{}).Error; err != nil {
		return fmt.Errorf("clean demo plugin fixture: %w", err)
	}
	return nil
}

func (r *GORMResetRepository) cleanPublicDemoRows(db *gorm.DB, user ResetUser) error {
	if err := db.Table("tenant_users").
		Where("tenant_id IN (?)", db.Table("tenants").Select("id").Where("slug = ?", user.Slug)).
		Delete(&publicTenantUserRow{}).Error; err != nil {
		return fmt.Errorf("clean tenant users for %s: %w", user.Slug, err)
	}
	if err := db.Table("tenants").Where("slug = ?", user.Slug).Delete(&publicTenantRow{}).Error; err != nil {
		return fmt.Errorf("clean tenant %s: %w", user.Slug, err)
	}
	if err := db.Table("users").Where("email = ?", user.Email).Delete(&publicUserRow{}).Error; err != nil {
		return fmt.Errorf("clean user %s: %w", user.Email, err)
	}
	return nil
}

type publicTenantUserRow struct{}

type publicTenantRow struct{}

type publicUserRow struct{}

type publicTenantPluginRow struct{}

type publicPluginRow struct{}
