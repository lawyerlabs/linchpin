package accounting

import (
	"context"
	"time"

	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type BackfillResult struct {
	Apply     bool `json:"apply"`
	WouldPost int  `json:"would_post"`
	Posted    int  `json:"posted"`
	Skipped   int  `json:"skipped"`
}

// BackfillMissing locks the caller's visible candidate rows in a consistent order. An
// existing unlinked journal entry needs human reconciliation; posting it again doubles the ledger.
func BackfillMissing(ctx context.Context, tx, candidates *gorm.DB, schema, tenantID, source, dateColumn string, closedThrough *time.Time, apply bool, post func(string) error) (BackfillResult, error) {
	result := BackfillResult{Apply: apply}
	entries, err := database.TenantTable(tx.WithContext(ctx), schema, "journal_entries")
	if err != nil {
		return result, err
	}
	var rows []struct {
		ID   string
		Date time.Time
	}
	if err = candidates.Select("id, "+dateColumn+" AS date").Where("tenant_id = ? AND journal_entry_id IS NULL", tenantID).Order("id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&rows).Error; err != nil {
		return result, err
	}
	for _, row := range rows {
		if closedThrough != nil && !row.Date.After(*closedThrough) {
			result.Skipped++
			continue
		}
		var count int64
		if err = entries.Session(&gorm.Session{}).Where("tenant_id = ? AND source_type = ? AND source_id = ?", tenantID, source, row.ID).Count(&count).Error; err != nil {
			return result, err
		}
		if count > 0 {
			result.Skipped++
			continue
		}
		if !apply {
			result.WouldPost++
			continue
		}
		if err = post(row.ID); err != nil {
			return result, err
		}
		result.Posted++
	}
	return result, nil
}
