package demo

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// StatusResponse represents the demo data status.
type StatusResponse struct {
	User     int          `json:"user"`
	Contacts EntityStatus `json:"contacts"`
}

// EntityStatus represents count and key identifiers for an entity type.
type EntityStatus struct {
	Count int      `json:"count"`
	Keys  []string `json:"keys"`
}

// StatusReader reads demo tenant status behind a reusable service boundary.
type StatusReader interface {
	ReadDemoStatus(ctx context.Context, schema string, userNum int) (StatusResponse, error)
}

type gormStatusReader struct {
	db *gorm.DB
}

// NewStatusReader creates a GORM-backed demo status reader.
func NewStatusReader(pool *pgxpool.Pool) (StatusReader, error) {
	if pool == nil {
		return nil, fmt.Errorf("database pool is not configured")
	}
	gormDB, err := newGormDBFromPool(context.Background(), pool)
	if err != nil {
		return nil, fmt.Errorf("create demo status GORM reader: %w", err)
	}
	return &gormStatusReader{db: gormDB}, nil
}

func (r *gormStatusReader) ReadDemoStatus(ctx context.Context, schema string, userNum int) (StatusResponse, error) {
	response := StatusResponse{User: userNum}
	if r == nil || r.db == nil {
		return response, fmt.Errorf("demo status reader is not configured")
	}

	steps := []struct {
		label  string
		read   func() (EntityStatus, error)
		assign func(EntityStatus)
	}{
		{
			label:  "contacts",
			read:   func() (EntityStatus, error) { return r.entityStatus(ctx, schema, "contacts", "name") },
			assign: func(status EntityStatus) { response.Contacts = status },
		},
	}

	for _, step := range steps {
		status, err := step.read()
		if err != nil {
			return response, fmt.Errorf("read %s status: %w", step.label, err)
		}
		step.assign(status)
	}

	return response, nil
}

func (r *gormStatusReader) entityStatus(ctx context.Context, schema, table, keyColumn string) (EntityStatus, error) {
	db, err := r.tenantTable(ctx, schema, table)
	if err != nil {
		return EntityStatus{}, err
	}

	var count int64
	if err := db.Count(&count).Error; err != nil {
		return EntityStatus{}, nil
	}

	var keys []string
	if err := db.Session(&gorm.Session{}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: keyColumn}}).
		Limit(10).
		Pluck(keyColumn, &keys).Error; err != nil {
		return EntityStatus{Count: int(count)}, nil
	}

	return EntityStatus{Count: int(count), Keys: keys}, nil
}

func (r *gormStatusReader) tenantTable(ctx context.Context, schema, table string) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("demo status reader is not configured")
	}
	qualifiedTable, err := database.QualifiedTable(schema, table)
	if err != nil {
		return nil, err
	}
	return r.db.WithContext(ctx).Table(qualifiedTable), nil
}
