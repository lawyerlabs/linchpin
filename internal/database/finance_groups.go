//go:build ee

package database

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// ReportingGroupRow is a finance reporting group (ADR-014) with its member firms, sorted by ID.
type ReportingGroupRow struct {
	ID                string
	Name              string
	ReportingCurrency string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	FirmIDs           []string `gorm:"-"`
}

// LockReportingGroup reads a group and its firms in tx. With lock set it takes FOR UPDATE on the
// group row, so concurrent changes to one group run one at a time. A missing group returns
// gorm.ErrRecordNotFound.
func LockReportingGroup(tx *gorm.DB, id string, lock bool) (ReportingGroupRow, error) {
	var g ReportingGroupRow
	q := "SELECT id::text, name, reporting_currency, created_at, updated_at FROM public.finance_reporting_groups WHERE id = ?"
	if lock {
		q += " FOR UPDATE"
	}
	res := tx.Raw(q, id).Scan(&g)
	if res.Error != nil {
		return g, res.Error
	}
	if res.RowsAffected == 0 {
		return g, gorm.ErrRecordNotFound
	}
	err := tx.Raw("SELECT tenant_id::text FROM public.finance_reporting_group_firms WHERE group_id = ? ORDER BY tenant_id", id).Scan(&g.FirmIDs).Error
	return g, err
}

// ReportingGroupCandidates lists groups with at least one firm where userID has an owner
// membership row. Callers must still check live access to every member firm.
func ReportingGroupCandidates(tx *gorm.DB, userID string) ([]string, error) {
	var ids []string
	err := tx.Raw(`SELECT DISTINCT gf.group_id::text FROM public.finance_reporting_group_firms gf
		JOIN public.tenant_users tu ON tu.tenant_id = gf.tenant_id AND tu.user_id = ? AND tu.role = 'owner'
		ORDER BY 1`, userID).Scan(&ids).Error
	return ids, err
}

// CreateReportingGroup inserts a group and its firms and returns the new ID.
func CreateReportingGroup(tx *gorm.DB, name, currency, createdBy string, firmIDs []string) (string, error) {
	var id string
	if err := tx.Raw("INSERT INTO public.finance_reporting_groups(name, reporting_currency, created_by) VALUES (?, ?, ?) RETURNING id::text", name, currency, createdBy).Scan(&id).Error; err != nil {
		return "", err
	}
	if id == "" {
		return "", errors.New("create reporting group: no id returned")
	}
	return id, setReportingGroupFirms(tx, id, firmIDs)
}

// UpdateReportingGroup renames the group when name is set and replaces its firms when firmIDs is non-nil.
func UpdateReportingGroup(tx *gorm.DB, id string, name *string, firmIDs []string) error {
	if name != nil {
		if err := tx.Exec("UPDATE public.finance_reporting_groups SET name = ?, updated_at = now() WHERE id = ?", *name, id).Error; err != nil {
			return err
		}
	}
	if firmIDs == nil {
		return nil
	}
	if err := tx.Exec("UPDATE public.finance_reporting_groups SET updated_at = now() WHERE id = ?", id).Error; err != nil {
		return err
	}
	if err := tx.Exec("DELETE FROM public.finance_reporting_group_firms WHERE group_id = ?", id).Error; err != nil {
		return err
	}
	return setReportingGroupFirms(tx, id, firmIDs)
}

func setReportingGroupFirms(tx *gorm.DB, id string, firmIDs []string) error {
	for _, firm := range firmIDs {
		if err := tx.Exec("INSERT INTO public.finance_reporting_group_firms(group_id, tenant_id) VALUES (?, ?)", id, firm).Error; err != nil {
			return err
		}
	}
	return nil
}

// DeleteReportingGroup removes a group; its firm rows cascade.
func DeleteReportingGroup(tx *gorm.DB, id string) error {
	return tx.Exec("DELETE FROM public.finance_reporting_groups WHERE id = ?", id).Error
}

// FinanceBaseCurrency reads a firm's Finance base currency from its own schema. A missing settings
// row reads as CAD, the finance_settings.default_currency column default.
func FinanceBaseCurrency(tx *gorm.DB, schema, tenantID string) (string, error) {
	table, err := QualifiedTable(schema, "finance_settings")
	if err != nil {
		return "", err
	}
	var currency string
	err = tx.Raw("SELECT COALESCE((SELECT default_currency FROM "+table+" WHERE tenant_id = ?), 'CAD')", tenantID).Scan(&currency).Error
	return currency, err
}
