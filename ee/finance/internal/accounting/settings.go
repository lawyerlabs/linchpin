package accounting

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrPermissionDenied is returned when the live role lacks the permission for the operation. Handlers map it to 403.
var ErrPermissionDenied = errors.New("permission denied")

// ErrNotFound is returned for a missing ledger record. Handlers map it to 404.
var ErrNotFound = gorm.ErrRecordNotFound

var currencyCodePattern = regexp.MustCompile(`^[A-Z]{3}$`)

// Settings is the tenant's Finance settings singleton.
type Settings struct {
	TenantID        string     `json:"tenant_id"`
	DefaultCurrency string     `json:"default_currency"`
	PeriodLockDate  *time.Time `json:"period_lock_date,omitempty"`
	CurrencyLocked  bool       `json:"currency_locked"`
}

// PeriodClose is one close or reopen history row.
type PeriodClose struct {
	ID             string     `json:"id"`
	Action         string     `json:"action"`
	LockDateBefore *time.Time `json:"lock_date_before,omitempty"`
	LockDateAfter  *time.Time `json:"lock_date_after,omitempty"`
	Note           string     `json:"note"`
	PerformedBy    string     `json:"performed_by"`
	PerformedAt    time.Time  `json:"performed_at"`
}

// GetSettings returns settings for a read. It never writes, so it is safe in a read-only
// transaction; a missing row reads as defaults.
func (s *Service) GetSettings(ctx context.Context, schemaName, tenantID string) (*Settings, error) {
	return s.repo.GetSettings(ctx, schemaName, tenantID)
}

// GetDefaultCurrency returns the tenant's Finance base currency, never empty.
func (s *Service) GetDefaultCurrency(ctx context.Context, schemaName, tenantID string) (string, error) {
	st, err := s.repo.GetSettings(ctx, schemaName, tenantID)
	if err != nil {
		return "", err
	}
	return st.DefaultCurrency, nil
}

// UpdateDefaultCurrency sets the base currency. The check and the write run under one row lock,
// so an entry that commits first makes this refuse, and this write first makes the entry wait.
func (s *Service) UpdateDefaultCurrency(ctx context.Context, schemaName, tenantID, userID, currency string) (*Settings, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if !currencyCodePattern.MatchString(currency) {
		return nil, fmt.Errorf("%w: currency must be a three-letter ISO code", ErrInvalidInput)
	}
	var out *Settings
	err := s.repo.WithTransaction(ctx, func(ctx context.Context) error {
		if err := s.RequireSettingsPermission(ctx, schemaName, tenantID, userID); err != nil {
			return err
		}
		if err := s.repo.WriteDefaultCurrency(ctx, schemaName, tenantID, currency); err != nil {
			return err
		}
		var err error
		out, err = s.repo.GetSettings(ctx, schemaName, tenantID)
		return err
	})
	return out, err
}

// ClosePeriod moves the lock date forward. Entries dated on or before it cannot be created,
// posted, or voided. Moving it backwards is a reopen.
func (s *Service) ClosePeriod(ctx context.Context, schemaName, tenantID, userID string, lockDate time.Time, note string) (*Settings, error) {
	d := normalizeJournalTemplateDate(lockDate)
	return s.writePeriodLock(ctx, schemaName, tenantID, userID, periodCloseAction, &d, note)
}

// ReopenPeriod moves the lock date backwards, or clears it when lockDate is nil.
func (s *Service) ReopenPeriod(ctx context.Context, schemaName, tenantID, userID string, lockDate *time.Time, note string) (*Settings, error) {
	var d *time.Time
	if lockDate != nil {
		n := normalizeJournalTemplateDate(*lockDate)
		d = &n
	}
	return s.writePeriodLock(ctx, schemaName, tenantID, userID, periodReopenAction, d, note)
}

// ListPeriodCloses returns close and reopen history, newest first.
func (s *Service) ListPeriodCloses(ctx context.Context, schemaName, tenantID string) ([]PeriodClose, error) {
	return s.repo.ListPeriodCloses(ctx, schemaName, tenantID)
}

// defaultCurrency mirrors the finance_settings.default_currency column default for a missing row.
const defaultCurrency = "CAD"

const (
	periodCloseAction  = "CLOSE"
	periodReopenAction = "REOPEN"
)

func (s *Service) writePeriodLock(ctx context.Context, schemaName, tenantID, userID, action string, lockDate *time.Time, note string) (*Settings, error) {
	note = strings.TrimSpace(note)
	var out *Settings
	err := s.repo.WithTransaction(ctx, func(ctx context.Context) error {
		if err := s.RequireApprovePermission(ctx, schemaName, tenantID, userID); err != nil {
			return err
		}
		if err := s.repo.WritePeriodLock(ctx, schemaName, tenantID, userID, action, lockDate, note); err != nil {
			return err
		}
		var err error
		out, err = s.repo.GetSettings(ctx, schemaName, tenantID)
		return err
	})
	return out, err
}

// RequireSettingsPermission checks manage_settings against the actor's live role. It runs in the
// caller's transaction, so the membership lock it takes holds until the write commits.
func (s *Service) RequireSettingsPermission(ctx context.Context, schemaName, tenantID, userID string) error {
	role, err := s.repo.ActorRole(ctx, schemaName, tenantID, userID)
	if err != nil {
		return err
	}
	if !tenant.GetRolePermissions(role).CanManageSettings {
		return fmt.Errorf("%w: role %q cannot manage finance settings", ErrPermissionDenied, role)
	}
	return nil
}

// RequireApprovePermission checks approve_entries against the actor's live role, in the caller's
// transaction like RequireSettingsPermission.
func (s *Service) RequireApprovePermission(ctx context.Context, schemaName, tenantID, userID string) error {
	role, err := s.repo.ActorRole(ctx, schemaName, tenantID, userID)
	if err != nil {
		return err
	}
	if !tenant.GetRolePermissions(role).CanApproveEntries {
		return fmt.Errorf("%w: role %q cannot approve ledger entries", ErrPermissionDenied, role)
	}
	return nil
}

// ActorRole returns the live role. tenant_users and users are public tables; both rows are locked
// FOR SHARE so a demotion or deactivation waits for the caller's transaction.
func (r *GORMRepository) ActorRole(ctx context.Context, schemaName, tenantID, userID string) (string, error) {
	var row struct{ Role string }
	err := database.Session(ctx, r.db).Raw(`SELECT m.role FROM public.tenant_users m
		JOIN public.users u ON u.id = m.user_id
		WHERE m.tenant_id = ? AND m.user_id = ? AND m.is_active AND u.is_active
		FOR SHARE OF m, u`, tenantID, userID).Scan(&row).Error
	if err != nil {
		return "", err
	}
	if row.Role == "" {
		return "", tenant.ErrUserNotInTenant
	}
	return row.Role, nil
}

// GetSettings reads the singleton without writing. A missing row reads as defaults.
func (r *GORMRepository) GetSettings(ctx context.Context, schemaName, tenantID string) (*Settings, error) {
	db, err := r.tenantTable(ctx, schemaName, "finance_settings")
	if err != nil {
		return nil, err
	}
	var row FinanceSettingsRow
	err = db.Where("tenant_id = ?", tenantID).Take(&row).Error
	st := &Settings{TenantID: tenantID, DefaultCurrency: defaultCurrency}
	if err == nil {
		st.DefaultCurrency = row.DefaultCurrency
		st.PeriodLockDate = row.PeriodLockDate
	} else if err != gorm.ErrRecordNotFound {
		return nil, err
	}
	locked, err := r.HasJournalEntries(ctx, schemaName, tenantID)
	if err != nil {
		return nil, err
	}
	st.CurrencyLocked = locked
	return st, nil
}

// HasJournalEntries reports whether any entry exists. Currency is locked once one does.
func (r *GORMRepository) HasJournalEntries(ctx context.Context, schemaName, tenantID string) (bool, error) {
	db, err := r.tenantTable(ctx, schemaName, "journal_entries")
	if err != nil {
		return false, err
	}
	var n int64
	if err := db.Where("tenant_id = ?", tenantID).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// WithTransaction runs fn in the caller's transaction, or a new one when none exists.
func (r *GORMRepository) WithTransaction(ctx context.Context, fn func(context.Context) error) error {
	return database.InTransaction(ctx, r.db, fn)
}

// lockSettings ensures the singleton exists and takes UPDATE on it. Entry writes take FOR SHARE
// on the same row, so this waits for in-flight writes and blocks new ones until it commits.
func (r *GORMRepository) lockSettings(ctx context.Context, schemaName, tenantID string) (*FinanceSettingsRow, error) {
	db, err := r.tenantTable(ctx, schemaName, "finance_settings")
	if err != nil {
		return nil, err
	}
	if err := db.Exec("INSERT INTO "+settingsTable(schemaName)+" (tenant_id) VALUES (?) ON CONFLICT (tenant_id) DO NOTHING", tenantID).Error; err != nil {
		return nil, fmt.Errorf("ensure finance settings: %w", err)
	}
	var row FinanceSettingsRow
	if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ?", tenantID).Take(&row).Error; err != nil {
		return nil, fmt.Errorf("lock finance settings: %w", err)
	}
	return &row, nil
}

// WriteDefaultCurrency sets the base currency unless an entry already exists. Must run inside
// WithTransaction.
func (r *GORMRepository) WriteDefaultCurrency(ctx context.Context, schemaName, tenantID, currency string) error {
	if _, err := r.lockSettings(ctx, schemaName, tenantID); err != nil {
		return err
	}
	has, err := r.HasJournalEntries(ctx, schemaName, tenantID)
	if err != nil {
		return err
	}
	if has {
		return fmt.Errorf("%w: default currency is locked once journal entries exist", ErrStateConflict)
	}
	db, err := r.tenantTable(ctx, schemaName, "finance_settings")
	if err != nil {
		return err
	}
	return db.Where("tenant_id = ?", tenantID).Updates(map[string]any{
		"default_currency": currency,
		"updated_at":       time.Now(),
	}).Error
}

// WritePeriodLock moves the lock date and appends history in the same transaction. The direction
// is checked under the row lock: a close may only move the lock forward, a reopen only back.
func (r *GORMRepository) WritePeriodLock(ctx context.Context, schemaName, tenantID, userID, action string, lockDate *time.Time, note string) error {
	row, err := r.lockSettings(ctx, schemaName, tenantID)
	if err != nil {
		return err
	}
	before := row.PeriodLockDate
	switch action {
	case periodCloseAction:
		if lockDate == nil {
			return fmt.Errorf("%w: close requires a lock date", ErrInvalidInput)
		}
		if before != nil && lockDate.Before(*before) {
			return fmt.Errorf("%w: close cannot move the lock date back; reopen first", ErrStateConflict)
		}
	case periodReopenAction:
		if before == nil {
			return fmt.Errorf("%w: no closed period to reopen", ErrStateConflict)
		}
		if lockDate != nil && !lockDate.Before(*before) {
			return fmt.Errorf("%w: reopen must move the lock date earlier", ErrStateConflict)
		}
	default:
		return fmt.Errorf("%w: unknown period action %q", ErrInvalidInput, action)
	}
	db, err := r.tenantTable(ctx, schemaName, "finance_settings")
	if err != nil {
		return err
	}
	if err := db.Where("tenant_id = ?", tenantID).Updates(map[string]any{
		"period_lock_date": lockDate,
		"updated_at":       time.Now(),
	}).Error; err != nil {
		return err
	}
	history, err := r.tenantTable(ctx, schemaName, "finance_period_closes")
	if err != nil {
		return err
	}
	return history.Create(&PeriodCloseRow{
		TenantID:       tenantID,
		Action:         action,
		LockDateBefore: before,
		LockDateAfter:  lockDate,
		Note:           note,
		PerformedBy:    userID,
	}).Error
}

// ListPeriodCloses returns history newest first.
func (r *GORMRepository) ListPeriodCloses(ctx context.Context, schemaName, tenantID string) ([]PeriodClose, error) {
	db, err := r.tenantTable(ctx, schemaName, "finance_period_closes")
	if err != nil {
		return nil, err
	}
	var rows []PeriodCloseRow
	if err := db.Where("tenant_id = ?", tenantID).Order("performed_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]PeriodClose, 0, len(rows))
	for _, row := range rows {
		out = append(out, PeriodClose{
			ID: row.ID, Action: row.Action, LockDateBefore: row.LockDateBefore,
			LockDateAfter: row.LockDateAfter, Note: row.Note, PerformedBy: row.PerformedBy, PerformedAt: row.PerformedAt,
		})
	}
	return out, nil
}
