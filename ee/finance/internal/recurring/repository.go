package recurring

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// repository handles all DB access for recurring invoice templates.
// It collapses legacy repository/service layering into the service (BRIEF rule 3).
type repository struct {
	db *gorm.DB
}

func newRepository(tx *gorm.DB) *repository { return &repository{db: tx} }

// table returns a scoped query for the named tenant schema table.
func (r *repository) table(ctx context.Context, schema, name string) (*gorm.DB, error) {
	return database.TenantTable(r.db.WithContext(ctx), schema, name)
}

// visible restricts a recurring_invoices query to non-held templates whose matter the actor can see.
func (r *repository) visible(ctx context.Context, q *gorm.DB, schema, tenantID, userID string) (*gorm.DB, error) {
	q = q.Where("source_state <> 'held'")
	if userID == "" {
		return q, nil
	}
	ids, err := contacts.NewGORMRepository(r.db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	return q.Where("matter_id IS NULL OR matter_id IN (?)", ids), nil
}

// insert saves a template header row.
func (r *repository) insert(ctx context.Context, schema string, ri *RecurringInvoice) error {
	t, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return err
	}
	if err := t.Create(ri).Error; err != nil {
		return fmt.Errorf("insert recurring invoice: %w", err)
	}
	return nil
}

// insertLine saves one template line.
func (r *repository) insertLine(ctx context.Context, schema string, line *RecurringInvoiceLine) error {
	t, err := r.table(ctx, schema, "recurring_invoice_lines")
	if err != nil {
		return err
	}
	if err := t.Create(line).Error; err != nil {
		return fmt.Errorf("insert recurring invoice line: %w", err)
	}
	return nil
}

// getByID returns the header (without lines). Returns ErrNotFound when missing or hidden.
func (r *repository) getByID(ctx context.Context, schema, tenantID, userID, id string) (*RecurringInvoice, error) {
	recurringTable, err := database.QualifiedTable(schema, "recurring_invoices")
	if err != nil {
		return nil, err
	}
	contactsTable, _ := database.QualifiedTable(schema, "contacts")

	var row struct {
		RecurringInvoice
		ContactNameCol string `gorm:"column:contact_name_col"`
	}
	q := r.db.WithContext(ctx).
		Table(recurringTable+" AS r").
		Select("r.*, COALESCE(c.name,'') AS contact_name_col").
		Joins("LEFT JOIN "+contactsTable+" AS c ON r.contact_id = c.id").
		Where("r.id = ? AND r.tenant_id = ?", id, tenantID)
	q, err = r.visible(ctx, q, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	if err := q.Take(&row).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, fmt.Errorf("get recurring invoice: %w", err)
	}
	ri := row.RecurringInvoice
	ri.ContactName = row.ContactNameCol
	return &ri, nil
}

// getLines returns the ordered lines for a template.
func (r *repository) getLines(ctx context.Context, schema, id string) ([]RecurringInvoiceLine, error) {
	t, err := r.table(ctx, schema, "recurring_invoice_lines")
	if err != nil {
		return nil, err
	}
	var lines []RecurringInvoiceLine
	if err := t.Where("recurring_invoice_id = ?", id).Order("line_number").Find(&lines).Error; err != nil {
		return nil, fmt.Errorf("get recurring invoice lines: %w", err)
	}
	return lines, nil
}

// list returns templates for a tenant, optionally filtered to active only.
func (r *repository) list(ctx context.Context, schema, tenantID, userID string, activeOnly bool) ([]RecurringInvoice, error) {
	recurringTable, err := database.QualifiedTable(schema, "recurring_invoices")
	if err != nil {
		return nil, err
	}
	contactsTable, _ := database.QualifiedTable(schema, "contacts")

	var rows []struct {
		RecurringInvoice
		ContactNameCol string `gorm:"column:contact_name_col"`
	}
	q := r.db.WithContext(ctx).
		Table(recurringTable+" AS r").
		Select("r.*, COALESCE(c.name,'') AS contact_name_col").
		Joins("LEFT JOIN "+contactsTable+" AS c ON r.contact_id = c.id").
		Where("r.tenant_id = ?", tenantID)
	if activeOnly {
		q = q.Where("r.is_active = TRUE")
	}
	q, err = r.visible(ctx, q, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	if err := q.Order("r.next_generation_date, r.name").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list recurring invoices: %w", err)
	}
	out := make([]RecurringInvoice, len(rows))
	for i, row := range rows {
		out[i] = row.RecurringInvoice
		out[i].ContactName = row.ContactNameCol
	}
	return out, nil
}

// update saves a template header.
func (r *repository) update(ctx context.Context, schema string, ri *RecurringInvoice) error {
	t, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return err
	}
	res := t.Where("id = ? AND tenant_id = ?", ri.ID, ri.TenantID).
		Updates(map[string]any{
			"name": ri.Name, "contact_id": ri.ContactID, "frequency": ri.Frequency,
			"end_date": ri.EndDate, "payment_terms_days": ri.PaymentTermsDays,
			"reference": ri.Reference, "notes": ri.Notes, "updated_at": ri.UpdatedAt,
			"matter_schedule_approved_by": ri.MatterScheduleApprovedBy,
			"pricing_review_required":     ri.PricingReviewRequired, "exchange_rate": ri.ExchangeRate,
			"send_email_on_generation": ri.SendEmailOnGeneration,
			"email_template_type":      ri.EmailTemplateType,
			"recipient_email_override": ri.RecipientEmailOverride,
			"attach_pdf_to_email":      ri.AttachPDFToEmail,
			"email_subject_override":   ri.EmailSubjectOverride,
			"email_message":            ri.EmailMessage,
		})
	if res.Error != nil {
		return fmt.Errorf("update recurring invoice: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// deleteLines removes all lines for a template.
func (r *repository) deleteLines(ctx context.Context, schema, id string) error {
	t, err := r.table(ctx, schema, "recurring_invoice_lines")
	if err != nil {
		return err
	}
	if err := t.Where("recurring_invoice_id = ?", id).Delete(&RecurringInvoiceLine{}).Error; err != nil {
		return fmt.Errorf("delete recurring invoice lines: %w", err)
	}
	return nil
}

// delete removes a template (and its lines via ON DELETE CASCADE).
func (r *repository) delete(ctx context.Context, schema, tenantID, id string) error {
	t, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return err
	}
	res := t.Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&RecurringInvoice{})
	if res.Error != nil {
		return fmt.Errorf("delete recurring invoice: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// setActive pauses or resumes a visible schedule. An authorized resume also
// approves matter-linked schedules that predate automated generation.
func (r *repository) setActive(ctx context.Context, schema, tenantID, userID, id string, active bool) error {
	ri, err := r.lockWritable(ctx, schema, tenantID, userID, id)
	if err != nil {
		return err
	}
	t, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return err
	}
	if active && ri.PricingReviewRequired {
		return fmt.Errorf("%w: correct the exchange rate and line tax treatments before resuming", ErrInvalid)
	}
	values := map[string]any{"is_active": active, "updated_at": time.Now()}
	if active && ri.MatterID != nil {
		values["matter_schedule_approved_by"] = userID
	}
	return t.Where("id = ? AND tenant_id = ?", id, tenantID).Updates(values).Error
}

func (r *repository) lockWritable(ctx context.Context, schema, tenantID, userID, id string) (*RecurringInvoice, error) {
	ri, err := r.lockByID(ctx, schema, tenantID, userID, id, false)
	if err != nil {
		return nil, err
	}
	if err := r.requireWritableMatter(ctx, schema, tenantID, userID, ri.MatterID); err != nil {
		return nil, err
	}
	return ri, nil
}

func (r *repository) requireWritableMatter(ctx context.Context, schema, tenantID, userID string, id *string) error {
	if id == nil {
		return nil
	}
	return contacts.NewGORMRepository(r.db).LockWritableMatter(ctx, schema, tenantID, *id, userID)
}

func scheduledTemplates(q *gorm.DB) *gorm.DB {
	return q.Where("((source_state = 'independent' AND source_invoice_id IS NULL) OR (source_state = 'invoice' AND source_invoice_id IS NOT NULL))").
		Where("matter_id IS NULL OR matter_schedule_approved_by IS NOT NULL")
}

// dueIDs returns IDs of active templates due for generation (next_generation_date <= asOf).
func (r *repository) dueIDs(ctx context.Context, schema, tenantID, userID string, asOf time.Time, scheduled bool) ([]string, error) {
	t, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return nil, err
	}
	var ids []string
	q := t.Where("tenant_id = ? AND is_active = TRUE AND next_generation_date <= ? AND (end_date IS NULL OR end_date >= ?)",
		tenantID, asOf, asOf)
	if scheduled {
		q = scheduledTemplates(q).
			Where("last_scheduled_date IS NULL OR last_scheduled_date < ?", asOf)
	} else {
		q, err = r.visible(ctx, q, schema, tenantID, userID)
		if err != nil {
			return nil, err
		}
	}
	err = q.Order("id").Pluck("id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("get due recurring invoice IDs: %w", err)
	}
	return ids, nil
}

// lockByID takes a FOR UPDATE row lock on a template. Used in generate to prevent double-generation.
func (r *repository) lockByID(ctx context.Context, schema, tenantID, userID, id string, scheduled bool) (*RecurringInvoice, error) {
	t, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return nil, err
	}
	if scheduled {
		t = scheduledTemplates(t)
	} else {
		t, err = r.visible(ctx, t, schema, tenantID, userID)
		if err != nil {
			return nil, err
		}
	}
	var ri RecurringInvoice
	err = t.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND tenant_id = ?", id, tenantID).Take(&ri).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock recurring invoice: %w", err)
	}
	return &ri, nil
}

// advanceAfterGeneration updates generation tracking fields in the same transaction as the invoice.
func (r *repository) advanceAfterGeneration(ctx context.Context, schema, tenantID, id string, nextDate, now time.Time, scheduledDay *time.Time) error {
	t, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return err
	}
	values := map[string]any{
		"next_generation_date": nextDate,
		"last_generated_at":    now,
		"updated_at":           now,
		"generated_count":      gorm.Expr("generated_count + 1"),
	}
	if scheduledDay != nil {
		values["last_scheduled_date"] = *scheduledDay
	}
	return t.Where("id = ? AND tenant_id = ?", id, tenantID).Updates(values).Error
}

// linkInvoice sets the recurring_invoice_id FK on a generated invoice.
func (r *repository) linkInvoice(ctx context.Context, schema, invoiceID, recurringID string) error {
	t, err := r.table(ctx, schema, "invoices")
	if err != nil {
		return err
	}
	return t.Where("id = ?", invoiceID).Update("recurring_invoice_id", recurringID).Error
}

// --- held / verify-source ---

func sourceManagerSubq(db *gorm.DB, tenantID, actorID string) *gorm.DB {
	return db.Table("public.tenant_users AS m").Select("m.user_id").
		Joins("JOIN public.users u ON u.id=m.user_id").
		Where("m.tenant_id=? AND m.user_id=? AND m.role IN ('owner','admin') AND m.is_active AND u.is_active", tenantID, actorID)
}

func (r *repository) listHeld(ctx context.Context, schema, tenantID, actorID string) ([]HeldTemplate, error) {
	t, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return nil, err
	}
	manager := sourceManagerSubq(r.db.WithContext(ctx), tenantID, actorID)
	var rows []HeldTemplate
	err = t.Select("id,contact_id").
		Where("tenant_id=? AND source_state='held' AND EXISTS (?)", tenantID, manager).
		Order("contact_id,id").Scan(&rows).Error
	return rows, err
}

func (r *repository) verifySource(ctx context.Context, schema, tenantID, id, actorID string, invoiceID *string) error {
	// Lock a manager row (SHARE), lock the template (UPDATE), optionally bind an invoice.
	var manager string
	err := sourceManagerSubq(r.db.WithContext(ctx), tenantID, actorID).
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&manager).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrSourceManager
	}
	if err != nil {
		return err
	}

	t, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return err
	}
	var held HeldTemplate
	err = t.Select("id,contact_id").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id=? AND id=? AND source_state='held'", tenantID, id).
		Take(&held).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	values := map[string]any{
		"source_state":                "independent",
		"source_invoice_id":           nil,
		"matter_schedule_approved_by": nil,
		"source_verified_by":          actorID,
		"source_verified_at":          time.Now().UTC(),
	}

	if invoiceID != nil {
		inv, err := r.table(ctx, schema, "invoices")
		if err != nil {
			return err
		}
		var row struct{ MatterID *string }
		err = inv.Select("matter_id").
			Clauses(clause.Locking{Strength: "SHARE"}).
			Where("tenant_id=? AND contact_id=? AND id=?", tenantID, held.ContactID, *invoiceID).
			Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if row.MatterID != nil {
			err = contacts.NewGORMRepository(r.db).LockWritableMatter(ctx, schema, tenantID, *row.MatterID, actorID)
			if errors.Is(err, contacts.ErrMatterNotFound) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		values["source_state"], values["source_invoice_id"], values["matter_id"] = "invoice", *invoiceID, row.MatterID
		if row.MatterID != nil {
			values["matter_schedule_approved_by"] = actorID
		}
	}

	t2, err := r.table(ctx, schema, "recurring_invoices")
	if err != nil {
		return err
	}
	return t2.Where("tenant_id=? AND id=?", tenantID, id).Updates(values).Error
}

func (r *repository) validateInvoiceContact(ctx context.Context, schema, tenantID string, ri *RecurringInvoice) error {
	if ri.InvoiceType != string(invoicing.InvoiceTypeCreditNote) {
		return nil
	}
	contact, err := contacts.NewGORMRepository(r.db).GetByID(ctx, schema, tenantID, ri.ContactID)
	if errors.Is(err, contacts.ErrContactNotFound) || err == nil && contact.ContactType == contacts.ContactTypeSupplier {
		return fmt.Errorf("%w: customer credit notes require a customer contact", ErrInvalid)
	}
	return err
}

// withItemSavepoint rolls back a failed generation before the batch can continue.
func (r *repository) withItemSavepoint(ctx context.Context, fn func() error) (itemErr, transactionErr error) {
	tx := r.db.WithContext(ctx)
	const savepoint = "recurring_item"
	if err := tx.Exec("SAVEPOINT " + savepoint).Error; err != nil {
		return nil, err
	}
	itemErr = fn()
	if itemErr != nil {
		if err := tx.Exec("ROLLBACK TO SAVEPOINT " + savepoint).Error; err != nil {
			return nil, err
		}
	}
	return itemErr, tx.Exec("RELEASE SAVEPOINT " + savepoint).Error
}
