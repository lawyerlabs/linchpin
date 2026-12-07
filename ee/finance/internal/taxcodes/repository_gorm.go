package taxcodes

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/internal/database"
)

// Repository stores tax codes and the defaults attached to accounts and contacts.
type Repository interface {
	List(ctx context.Context, schemaName, tenantID string, includeInactive bool) ([]TaxCode, error)
	Find(ctx context.Context, schemaName, tenantID, column string, value string) (*TaxCode, error)
	Create(ctx context.Context, schemaName string, code *TaxCode) error
	// Update saves the editable fields. A non-nil closed period is stored in the same
	// transaction, as the rate that applied before code.Rate.
	Update(ctx context.Context, schemaName string, code *TaxCode, closed *RatePeriod) error
	SetDefault(ctx context.Context, schemaName, tenantID, ownerTable, ownerID string, taxCodeID *string) (bool, error)
	DefaultCodeID(ctx context.Context, schemaName, tenantID, ownerTable, ownerID string) (*string, error)
	ListDefaults(ctx context.Context, schemaName, tenantID, ownerTable string) (map[string]string, error)
}

// GORMRepository implements Repository using GORM.
type GORMRepository struct {
	db *gorm.DB
}

// NewGORMRepository creates a GORM tax code repository.
func NewGORMRepository(db *gorm.DB) *GORMRepository { return &GORMRepository{db: db} }

type row struct {
	ID         string
	TenantID   string
	Code       string
	Name       string
	Kind       string
	Rate       decimal.Decimal
	AppliesTo  string
	ITCPercent decimal.Decimal `gorm:"column:itc_percent"`
	IsActive   bool
	IsSystem   bool
	CreatedAt  time.Time
}

func (r row) toTaxCode() TaxCode {
	return TaxCode{ID: r.ID, TenantID: r.TenantID, Code: r.Code, Name: r.Name, Kind: Kind(r.Kind), Rate: r.Rate,
		AppliesTo: AppliesTo(r.AppliesTo), ITCPercent: r.ITCPercent, IsActive: r.IsActive, IsSystem: r.IsSystem, CreatedAt: r.CreatedAt}
}

const columns = "id::text AS id, tenant_id::text AS tenant_id, code, name, kind, rate, applies_to, itc_percent, is_active, is_system, created_at"

// session is the caller's transaction when one is open, so lookups see uncommitted writes.
func (r *GORMRepository) session(ctx context.Context) *gorm.DB { return database.Session(ctx, r.db) }

func (r *GORMRepository) table(ctx context.Context, schemaName, name string) (*gorm.DB, error) {
	return database.TenantTable(r.session(ctx), schemaName, name)
}

// List returns the tenant's tax codes, system codes first.
func (r *GORMRepository) List(ctx context.Context, schemaName, tenantID string, includeInactive bool) ([]TaxCode, error) {
	db, err := r.table(ctx, schemaName, "tax_codes")
	if err != nil {
		return nil, err
	}
	q := db.Select(columns).Where("tenant_id = ?", tenantID)
	if !includeInactive {
		q = q.Where("is_active = true")
	}
	var rows []row
	if err := q.Order("is_system DESC, code").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list tax codes: %w", err)
	}
	out := make([]TaxCode, len(rows))
	for i, rw := range rows {
		out[i] = rw.toTaxCode()
	}
	if err := r.attachHistory(ctx, schemaName, tenantID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Find returns a tax code by "id" or by "code" (case-insensitive), or ErrNotFound.
func (r *GORMRepository) Find(ctx context.Context, schemaName, tenantID, column, value string) (*TaxCode, error) {
	db, err := r.table(ctx, schemaName, "tax_codes")
	if err != nil {
		return nil, err
	}
	q := db.Select(columns).Where("tenant_id = ?", tenantID)
	switch column {
	case "id":
		q = q.Where("id = ?", value)
	case "code":
		q = q.Where("upper(code) = upper(?)", value)
	default:
		return nil, fmt.Errorf("unsupported tax code lookup %q", column)
	}
	var rows []row
	if err := q.Limit(1).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("get tax code: %w", err)
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	codes := []TaxCode{rows[0].toTaxCode()}
	if err := r.attachHistory(ctx, schemaName, tenantID, codes); err != nil {
		return nil, err
	}
	return &codes[0], nil
}

type rateRow struct {
	TaxCodeID string
	Rate      decimal.Decimal
	ValidFrom *time.Time
	ValidTo   time.Time
}

// attachHistory loads each code's earlier rates, oldest first.
func (r *GORMRepository) attachHistory(ctx context.Context, schemaName, tenantID string, codes []TaxCode) error {
	if len(codes) == 0 {
		return nil
	}
	db, err := r.table(ctx, schemaName, "tax_code_rates")
	if err != nil {
		return err
	}
	ids := make([]string, len(codes))
	for i := range codes {
		ids[i] = codes[i].ID
	}
	var rows []rateRow
	if err := db.Select("tax_code_id::text AS tax_code_id, rate, valid_from, valid_to").
		Where("tenant_id = ? AND tax_code_id IN ?", tenantID, ids).Order("valid_to").Scan(&rows).Error; err != nil {
		return fmt.Errorf("list tax code rates: %w", err)
	}
	byCode := make(map[string][]RatePeriod, len(codes))
	for _, rw := range rows {
		byCode[rw.TaxCodeID] = append(byCode[rw.TaxCodeID], RatePeriod{Rate: rw.Rate, ValidFrom: rw.ValidFrom, ValidTo: rw.ValidTo})
	}
	for i := range codes {
		codes[i].RateHistory = byCode[codes[i].ID]
	}
	return nil
}

// Create inserts a tax code.
func (r *GORMRepository) Create(ctx context.Context, schemaName string, code *TaxCode) error {
	db, err := r.table(ctx, schemaName, "tax_codes")
	if err != nil {
		return err
	}
	values := map[string]interface{}{
		"id": code.ID, "tenant_id": code.TenantID, "code": code.Code, "name": code.Name, "kind": string(code.Kind),
		"rate": code.Rate.String(), "applies_to": string(code.AppliesTo), "itc_percent": code.ITCPercent.String(),
		"is_active": code.IsActive, "is_system": code.IsSystem, "created_at": code.CreatedAt,
	}
	if err := db.Create(values).Error; err != nil {
		return fmt.Errorf("create tax code: %w", err)
	}
	return nil
}

// Update saves the editable fields of a tax code and, when the rate changed, the closed period.
func (r *GORMRepository) Update(ctx context.Context, schemaName string, code *TaxCode, closed *RatePeriod) error {
	return r.session(ctx).Transaction(func(tx *gorm.DB) error {
		codes, err := database.TenantTable(tx, schemaName, "tax_codes")
		if err != nil {
			return err
		}
		if closed != nil {
			if err := checkRateUnchanged(tx, schemaName, code, closed); err != nil {
				return err
			}
		}
		values := map[string]interface{}{
			"name": code.Name, "applies_to": string(code.AppliesTo),
			"itc_percent": code.ITCPercent.String(), "is_active": code.IsActive,
		}
		// Only a checked rate change writes the rate; otherwise a stale read could undo one.
		if closed != nil {
			values["rate"] = code.Rate.String()
		}
		res := codes.Where("id = ? AND tenant_id = ?", code.ID, code.TenantID).Updates(values)
		if res.Error != nil {
			return fmt.Errorf("update tax code: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		if closed == nil {
			return nil
		}
		rates, err := database.TenantTable(tx, schemaName, "tax_code_rates")
		if err != nil {
			return err
		}
		history := map[string]interface{}{
			"tenant_id": code.TenantID, "tax_code_id": code.ID, "rate": closed.Rate.String(),
			"valid_from": closed.ValidFrom, "valid_to": closed.ValidTo,
		}
		if err := rates.Create(history).Error; err != nil {
			return fmt.Errorf("record previous tax rate: %w", err)
		}
		return nil
	})
}

// checkRateUnchanged locks the code's row and checks that its rate and rate history are still
// what closed was worked out from: the rate being closed is the current one, and it started the
// day after the last recorded period ended. Two rate changes saved at once then cannot both
// close the same period.
func checkRateUnchanged(tx *gorm.DB, schemaName string, code *TaxCode, closed *RatePeriod) error {
	codes, err := database.TenantTable(tx, schemaName, "tax_codes")
	if err != nil {
		return err
	}
	var current struct{ Rate decimal.Decimal }
	if err := codes.Select("rate").Where("id = ? AND tenant_id = ?", code.ID, code.TenantID).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&current).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("lock tax code: %w", err)
	}
	rates, err := database.TenantTable(tx, schemaName, "tax_code_rates")
	if err != nil {
		return err
	}
	var last struct{ ValidTo *time.Time }
	if err := rates.Select("max(valid_to) AS valid_to").Where("tax_code_id = ? AND tenant_id = ?", code.ID, code.TenantID).
		Take(&last).Error; err != nil {
		return fmt.Errorf("read tax rate history: %w", err)
	}
	startedAfterLast := (last.ValidTo == nil) == (closed.ValidFrom == nil)
	if last.ValidTo != nil && closed.ValidFrom != nil {
		startedAfterLast = dateOnly(*last.ValidTo).AddDate(0, 0, 1).Equal(dateOnly(*closed.ValidFrom))
	}
	if !current.Rate.Equal(closed.Rate) || !startedAfterLast {
		return ErrRateChanged
	}
	return nil
}

// Contact defaults live in finance_contact_terms (keyed by contact_id), so core contacts carry
// no finance columns. Account defaults live on the finance-owned accounts table.
func ownerKey(ownerTable string) (table, key string, err error) {
	switch ownerTable {
	case "accounts":
		return "accounts", "id", nil
	case "contacts":
		return "finance_contact_terms", "contact_id", nil
	}
	return "", "", fmt.Errorf("unsupported tax code owner %q", ownerTable)
}

// SetDefault sets or clears the default tax code of an account or contact. It reports whether
// the owner exists.
func (r *GORMRepository) SetDefault(ctx context.Context, schemaName, tenantID, ownerTable, ownerID string, taxCodeID *string) (bool, error) {
	var value interface{}
	if taxCodeID != nil {
		value = *taxCodeID
	}
	if ownerTable == "contacts" {
		contacts, err := r.table(ctx, schemaName, "contacts")
		if err != nil {
			return false, err
		}
		var n int64
		if err := contacts.Where("id = ? AND tenant_id = ?", ownerID, tenantID).Count(&n).Error; err != nil {
			return false, fmt.Errorf("find contact: %w", err)
		}
		if n == 0 {
			return false, nil
		}
		terms, err := database.QualifiedTable(schemaName, "finance_contact_terms")
		if err != nil {
			return false, err
		}
		if err := r.session(ctx).Exec("INSERT INTO "+terms+" (contact_id, tenant_id, default_tax_code_id) VALUES (?, ?, ?)"+
			" ON CONFLICT (contact_id) DO UPDATE SET default_tax_code_id = EXCLUDED.default_tax_code_id, updated_at = NOW()"+
			" WHERE "+terms+".tenant_id = EXCLUDED.tenant_id", ownerID, tenantID, value).Error; err != nil {
			return false, fmt.Errorf("set default tax code: %w", err)
		}
		return true, nil
	}
	db, err := r.table(ctx, schemaName, "accounts")
	if err != nil {
		return false, err
	}
	res := db.Where("id = ? AND tenant_id = ?", ownerID, tenantID).Updates(map[string]interface{}{"default_tax_code_id": value})
	if res.Error != nil {
		return false, fmt.Errorf("set default tax code: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// DefaultCodeID returns the default tax code ID of an account or contact, or nil.
func (r *GORMRepository) DefaultCodeID(ctx context.Context, schemaName, tenantID, ownerTable, ownerID string) (*string, error) {
	table, key, err := ownerKey(ownerTable)
	if err != nil {
		return nil, err
	}
	db, err := r.table(ctx, schemaName, table)
	if err != nil {
		return nil, err
	}
	var owners []struct{ DefaultTaxCodeID *string }
	if err := db.Select("default_tax_code_id::text AS default_tax_code_id").Where(key+" = ? AND tenant_id = ?", ownerID, tenantID).Scan(&owners).Error; err != nil {
		return nil, fmt.Errorf("read default tax code: %w", err)
	}
	if len(owners) == 0 {
		return nil, nil
	}
	return owners[0].DefaultTaxCodeID, nil
}

// ListDefaults returns owner ID -> default tax code ID for every account or contact that has one.
func (r *GORMRepository) ListDefaults(ctx context.Context, schemaName, tenantID, ownerTable string) (map[string]string, error) {
	table, key, err := ownerKey(ownerTable)
	if err != nil {
		return nil, err
	}
	db, err := r.table(ctx, schemaName, table)
	if err != nil {
		return nil, err
	}
	var owners []struct{ ID, DefaultTaxCodeID string }
	if err := db.Select(key+"::text AS id, default_tax_code_id::text AS default_tax_code_id").
		Where("tenant_id = ? AND default_tax_code_id IS NOT NULL", tenantID).Scan(&owners).Error; err != nil {
		return nil, fmt.Errorf("list default tax codes: %w", err)
	}
	defaults := make(map[string]string, len(owners))
	for _, o := range owners {
		defaults[o.ID] = o.DefaultTaxCodeID
	}
	return defaults, nil
}
