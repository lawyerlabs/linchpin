package invoicing

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

func (s *Service) table(ctx context.Context, schema, name string) (*gorm.DB, error) {
	return database.TenantTable(s.db.WithContext(ctx), schema, name)
}

// visible restricts an invoices query to documents with no matter or a matter the actor can see.
func (s *Service) visible(ctx context.Context, q *gorm.DB, schema, tenantID, userID string) (*gorm.DB, error) {
	if userID == "" {
		return nil, errors.New("invoice access requires an actor")
	}
	ids, err := contacts.NewGORMRepository(s.db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	return q.Where("matter_id IS NULL OR matter_id IN (?)", ids), nil
}

// lockWritableMatter takes the core write lock on a matter. An unwritable matter reads as not found.
func (s *Service) lockWritableMatter(ctx context.Context, schema, tenantID, userID string, matterID *string) error {
	if matterID == nil {
		return nil
	}
	if userID == "" {
		return errors.New("invoice access requires an actor")
	}
	err := contacts.NewGORMRepository(s.db).LockWritableMatter(ctx, schema, tenantID, *matterID, userID)
	if errors.Is(err, contacts.ErrMatterNotFound) {
		return ErrNotFound
	}
	return err
}

// ErrScheduledMatterMissing means a firm-owned schedule refers to a removed matter.
var ErrScheduledMatterMissing = errors.New("scheduled invoice matter missing")

func (s *Service) lockScheduledMatter(ctx context.Context, schema, tenantID string, matterID *string) error {
	if matterID == nil {
		return nil
	}
	matters, err := s.table(ctx, schema, "matters")
	if err != nil {
		return err
	}
	var id string
	err = matters.Select("id").Where("tenant_id = ? AND id = ?", tenantID, *matterID).
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrScheduledMatterMissing
	}
	return err
}

func (s *Service) loadLines(ctx context.Context, schema string, inv *Invoice) error {
	lines, err := s.table(ctx, schema, "invoice_lines")
	if err != nil {
		return err
	}
	if err := lines.Where("invoice_id = ? AND tenant_id = ?", inv.ID, inv.TenantID).Order("line_number").Find(&inv.Lines).Error; err != nil {
		return fmt.Errorf("get invoice lines: %w", err)
	}
	return nil
}

// lock takes the row lock on a document, then the write lock on its matter, and reads its lines.
func (s *Service) lock(ctx context.Context, schema, tenantID, userID, id string) (*Invoice, error) {
	q, err := s.table(ctx, schema, "invoices")
	if err != nil {
		return nil, err
	}
	var inv Invoice
	err = q.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ?", id, tenantID).Take(&inv).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock invoice: %w", err)
	}
	if err := s.lockWritableMatter(ctx, schema, tenantID, userID, inv.MatterID); err != nil {
		return nil, err
	}
	return &inv, s.loadLines(ctx, schema, &inv)
}

// LockAll is lockAll for other finance services that must hold documents (and write access to
// their matters) for the rest of the transaction.
func (s *Service) LockAll(ctx context.Context, schema, tenantID, userID string, ids ...string) (map[string]*Invoice, error) {
	return s.lockAll(ctx, schema, tenantID, userID, ids...)
}

// lockAll locks several documents in ID order, so concurrent multi-document changes cannot deadlock.
func (s *Service) lockAll(ctx context.Context, schema, tenantID, userID string, ids ...string) (map[string]*Invoice, error) {
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	out := make(map[string]*Invoice, len(sorted))
	for _, id := range sorted {
		if _, done := out[id]; done {
			continue
		}
		inv, err := s.lock(ctx, schema, tenantID, userID, id)
		if err != nil {
			return nil, err
		}
		out[id] = inv
	}
	return out, nil
}

func (s *Service) update(ctx context.Context, schema, tenantID, id string, values map[string]any) error {
	q, err := s.table(ctx, schema, "invoices")
	if err != nil {
		return err
	}
	values["updated_at"] = time.Now()
	res := q.Where("id = ? AND tenant_id = ?", id, tenantID).Updates(values)
	if res.Error != nil {
		return fmt.Errorf("update invoice: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) insert(ctx context.Context, schema string, inv *Invoice) error {
	// Serialize generated numbers for this tenant and document type.
	if err := s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", inv.TenantID+":"+string(inv.InvoiceType)).Error; err != nil {
		return err
	}
	number, err := s.nextNumber(ctx, schema, inv.TenantID, inv.InvoiceType)
	if err != nil {
		return err
	}
	inv.InvoiceNumber = number
	invoices, err := s.table(ctx, schema, "invoices")
	if err != nil {
		return err
	}
	if err := invoices.Create(inv).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.ConstraintName == "invoices_matter_owner_fk" {
			return invalid("matter must belong to the invoice contact")
		}
		return fmt.Errorf("insert invoice: %w", err)
	}
	lines, err := s.table(ctx, schema, "invoice_lines")
	if err != nil {
		return err
	}
	if err := lines.Create(&inv.Lines).Error; err != nil {
		return fmt.Errorf("insert invoice lines: %w", err)
	}
	return nil
}

// nextNumber continues the highest number of the type. Sales invoices follow the tenant's
// sales_invoice_numbering setting when it names a start; others use INV-/BILL-/CN-/VCN- and 5 digits.
func (s *Service) nextNumber(ctx context.Context, schema, tenantID string, t InvoiceType) (string, error) {
	prefix := map[InvoiceType]string{InvoiceTypeSales: "INV-", InvoiceTypePurchase: "BILL-", InvoiceTypeCreditNote: "CN-", InvoiceTypePurchaseCreditNote: "VCN-"}[t]
	width, start := 5, int64(1)
	pattern := regexp.QuoteMeta(prefix) + "([0-9]+)$"
	if t == InvoiceTypeSales {
		var cfg struct {
			Start  int64
			Prefix string
		}
		if err := s.db.WithContext(ctx).Table("public.tenants").Select(`
			COALESCE((settings->'sales_invoice_numbering'->>'start')::bigint, 0) AS start,
			COALESCE(settings->'sales_invoice_numbering'->>'prefix', '') AS prefix`).Where("id = ?", tenantID).Scan(&cfg).Error; err != nil {
			return "", fmt.Errorf("read invoice numbering: %w", err)
		}
		if cfg.Start > 0 {
			start, prefix, width = cfg.Start, cfg.Prefix, 0
			pattern = "^" + regexp.QuoteMeta(prefix) + "([0-9]+)$"
		}
	}
	invoices, err := s.table(ctx, schema, "invoices")
	if err != nil {
		return "", err
	}
	var digits string
	if err := invoices.Select("GREATEST(?, COALESCE(MAX(substring(invoice_number FROM ?)::numeric), 0) + 1)::text", start, pattern).
		Where("tenant_id = ? AND invoice_type = ?", tenantID, t).Scan(&digits).Error; err != nil {
		return "", fmt.Errorf("generate invoice number: %w", err)
	}
	if len(digits) < width {
		digits = strings.Repeat("0", width-len(digits)) + digits
	}
	return prefix + digits, nil
}

// paymentTermsDays is the contact's finance payment terms, or 14 days when none are set.
func (s *Service) paymentTermsDays(ctx context.Context, schema, tenantID, contactID string) (int, error) {
	terms, err := s.table(ctx, schema, "finance_contact_terms")
	if err != nil {
		return 0, err
	}
	var days []*int
	if err := terms.Where("tenant_id = ? AND contact_id = ?", tenantID, contactID).Pluck("payment_terms_days", &days).Error; err != nil {
		return 0, fmt.Errorf("read payment terms: %w", err)
	}
	if len(days) == 0 || days[0] == nil {
		return 14, nil
	}
	return *days[0], nil
}

// BackfillMissing posts visible imported documents at their original issue dates. The
// normal posting path uses the requesting actor and the locked document's original lines.
func (s *Service) BackfillMissing(ctx context.Context, schema, tenantID, userID string, closedThrough *time.Time, apply bool) (accounting.BackfillResult, error) {
	q, err := s.table(ctx, schema, "invoices")
	if err != nil {
		return accounting.BackfillResult{}, err
	}
	q, err = s.visible(ctx, q, schema, tenantID, userID)
	if err != nil {
		return accounting.BackfillResult{}, err
	}
	q = q.Where("status IN ? AND total <> 0", []InvoiceStatus{StatusSent, StatusPartiallyPaid, StatusPaid, StatusOverdue})
	return accounting.BackfillMissing(ctx, s.db, q, schema, tenantID, accounting.SourceTypeInvoice, "issue_date", closedThrough, apply, func(id string) error {
		inv, err := s.lock(ctx, schema, tenantID, userID, id)
		if err != nil {
			return err
		}
		entry, err := s.post(ctx, schema, userID, inv)
		if err != nil {
			return err
		}
		return s.update(ctx, schema, tenantID, id, map[string]any{"journal_entry_id": entry})
	})
}
