package finance

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
)

type GroupConsolidationConfig struct {
	UnsupportedStructure       bool                       `json:"unsupported_structure"`
	UnsupportedStructureReason string                     `json:"unsupported_structure_reason"`
	AccountMaps                []GroupAccountMap          `json:"account_maps"`
	ContactMaps                []GroupContactMap          `json:"contact_maps"`
	IntercompanyAccounts       []GroupIntercompanyAccount `json:"intercompany_accounts"`
	Rates                      []GroupTranslationRate     `json:"rates"`
}
type GroupAccountMap struct{ TenantID, AccountID, GroupCode string }
type GroupContactMap struct{ TenantID, ContactID, CounterpartyTenantID string }
type GroupIntercompanyAccount struct{ TenantID, AccountID, Kind string }
type GroupTranslationRate struct{ FromCurrency, ToCurrency, RateType, RateDate, Rate, Source string }

func getGroupConsolidationConfig(tx *gorm.DB, id string) (GroupConsolidationConfig, error) {
	var c GroupConsolidationConfig
	_ = tx.Raw("SELECT unsupported_structure, unsupported_structure_reason FROM public.finance_group_consolidation_settings WHERE group_id=?", id).Scan(&c).Error
	if err := tx.Raw("SELECT tenant_id::text, account_id::text, group_code FROM public.finance_group_account_maps WHERE group_id=? ORDER BY tenant_id, account_id", id).Scan(&c.AccountMaps).Error; err != nil {
		return c, err
	}
	if err := tx.Raw("SELECT tenant_id::text, contact_id::text, counterparty_tenant_id::text FROM public.finance_group_contact_maps WHERE group_id=? ORDER BY tenant_id, contact_id", id).Scan(&c.ContactMaps).Error; err != nil {
		return c, err
	}
	if err := tx.Raw("SELECT tenant_id::text, account_id::text, kind FROM public.finance_group_intercompany_accounts WHERE group_id=? ORDER BY tenant_id, kind", id).Scan(&c.IntercompanyAccounts).Error; err != nil {
		return c, err
	}
	return c, tx.Raw("SELECT from_currency, to_currency, rate_type, rate_date::text, rate::text, source FROM public.finance_group_translation_rates WHERE group_id=? ORDER BY rate_date", id).Scan(&c.Rates).Error
}

func putGroupConsolidationConfig(ctx context.Context, tx *gorm.DB, id string, firms []GroupFirm, in GroupConsolidationConfig) error {
	firm := map[string]GroupFirm{}
	for _, f := range firms {
		firm[f.TenantID] = f
	}
	if in.UnsupportedStructure && strings.TrimSpace(in.UnsupportedStructureReason) == "" {
		return ErrGroupInvalid
	}
	if err := validateGroupReferences(ctx, tx, firm, in); err != nil {
		return err
	}
	if err := tx.Exec("INSERT INTO public.finance_group_consolidation_settings(group_id,unsupported_structure,unsupported_structure_reason) VALUES(?,?,?) ON CONFLICT(group_id) DO UPDATE SET unsupported_structure=EXCLUDED.unsupported_structure,unsupported_structure_reason=EXCLUDED.unsupported_structure_reason,updated_at=now()", id, in.UnsupportedStructure, strings.TrimSpace(in.UnsupportedStructureReason)).Error; err != nil {
		return err
	}
	for _, table := range []string{"finance_group_account_maps", "finance_group_contact_maps", "finance_group_intercompany_accounts", "finance_group_translation_rates"} {
		if err := tx.Exec("DELETE FROM public."+table+" WHERE group_id=?", id).Error; err != nil {
			return err
		}
	}
	for _, x := range in.AccountMaps {
		if err := tx.Exec("INSERT INTO public.finance_group_account_maps(group_id,tenant_id,account_id,group_code) VALUES(?,?,?,?)", id, x.TenantID, x.AccountID, x.GroupCode).Error; err != nil {
			return err
		}
	}
	for _, x := range in.ContactMaps {
		if err := tx.Exec("INSERT INTO public.finance_group_contact_maps(group_id,tenant_id,contact_id,counterparty_tenant_id) VALUES(?,?,?,?)", id, x.TenantID, x.ContactID, x.CounterpartyTenantID).Error; err != nil {
			return err
		}
	}
	for _, x := range in.IntercompanyAccounts {
		if err := tx.Exec("INSERT INTO public.finance_group_intercompany_accounts(group_id,tenant_id,account_id,kind) VALUES(?,?,?,?)", id, x.TenantID, x.AccountID, x.Kind).Error; err != nil {
			return err
		}
	}
	for _, x := range in.Rates {
		if err := tx.Exec("INSERT INTO public.finance_group_translation_rates(group_id,from_currency,to_currency,rate_type,rate_date,rate,source) VALUES(?,?,?,?,?,?,?)", id, x.FromCurrency, x.ToCurrency, x.RateType, x.RateDate, x.Rate, x.Source).Error; err != nil {
			return err
		}
	}
	return nil
}

// Cross-schema IDs are validated with tenant-scoped queries but failures deliberately disclose no firm.
func validateGroupReferences(ctx context.Context, tx *gorm.DB, firms map[string]GroupFirm, in GroupConsolidationConfig) error {
	check := func(tenantID, rawID, table string) error {
		f, ok := firms[tenantID]
		if !ok {
			return ErrGroupInvalid
		}
		id, err := uuid.Parse(rawID)
		if err != nil {
			return ErrGroupInvalid
		}
		q, err := database.QualifiedTable(f.Schema, table)
		if err != nil {
			return err
		}
		var n int64
		if err = tx.WithContext(ctx).Table(q).Where("id=? AND tenant_id=?", id.String(), tenantID).Count(&n).Error; err != nil {
			return err
		}
		if n != 1 {
			return ErrGroupInvalid
		}
		return nil
	}
	for _, x := range in.AccountMaps {
		if err := check(x.TenantID, x.AccountID, "accounts"); err != nil {
			return err
		}
	}
	for _, x := range in.IntercompanyAccounts {
		if err := check(x.TenantID, x.AccountID, "accounts"); err != nil {
			return err
		}
	}
	for _, x := range in.ContactMaps {
		if _, ok := firms[x.CounterpartyTenantID]; !ok {
			return ErrGroupInvalid
		}
		if err := check(x.TenantID, x.ContactID, "contacts"); err != nil {
			return err
		}
	}
	for _, x := range in.Rates {
		if !strings.Contains(" closing average historical ", " "+x.RateType+" ") || len(x.FromCurrency) != 3 || len(x.ToCurrency) != 3 || strings.TrimSpace(x.Source) == "" {
			return fmt.Errorf("%w: invalid translation rate", ErrGroupInvalid)
		}
	}
	return nil
}
