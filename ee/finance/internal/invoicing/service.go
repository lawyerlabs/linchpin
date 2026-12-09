package invoicing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// Service runs invoicing inside one host ledger transaction. Ledger and tax services must be
// built on the same transaction so a document and its journal entry commit together.
type Service struct {
	db     *gorm.DB
	ledger *accounting.Service
	taxes  taxcodes.LineResolver
}

// NewService binds invoicing to the transaction tx and the ledger and tax services built on it.
func NewService(tx *gorm.DB, ledger *accounting.Service, taxes taxcodes.LineResolver) *Service {
	return &Service{db: tx, ledger: ledger, taxes: taxes}
}

// Create saves a draft document with a generated number.
func (s *Service) Create(ctx context.Context, schema, tenantID, userID string, req *CreateInvoiceRequest) (*Invoice, error) {
	return s.create(ctx, schema, tenantID, userID, req, false)
}

// CreateScheduledDraft is for a firm-owned schedule already approved under a
// matter write lock. It retains the matter link and creates only a draft.
func (s *Service) CreateScheduledDraft(ctx context.Context, schema, tenantID, actorID string, req *CreateInvoiceRequest) (*Invoice, error) {
	return s.create(ctx, schema, tenantID, actorID, req, true)
}

func (s *Service) create(ctx context.Context, schema, tenantID, userID string, req *CreateInvoiceRequest, scheduled bool) (*Invoice, error) {
	if scheduled {
		if err := s.lockScheduledMatter(ctx, schema, tenantID, req.MatterID); err != nil {
			return nil, err
		}
	}
	if _, err := uuid.Parse(req.ContactID); err != nil {
		return nil, invalid("contact_id must be a valid UUID")
	}
	if !req.InvoiceType.valid() {
		return nil, invalid("invoice_type must be SALES, PURCHASE, CREDIT_NOTE or PURCHASE_CREDIT_NOTE")
	}
	contact, err := contacts.NewGORMRepository(s.db).GetByID(ctx, schema, tenantID, req.ContactID)
	if errors.Is(err, contacts.ErrContactNotFound) {
		return nil, invalid("contact not found")
	}
	if err != nil {
		return nil, err
	}
	if req.InvoiceType == InvoiceTypeCreditNote && contact.ContactType == contacts.ContactTypeSupplier {
		return nil, invalid("a CREDIT_NOTE is a customer credit; for a credit from a supplier use PURCHASE_CREDIT_NOTE")
	}

	now := time.Now()
	inv := &Invoice{
		ID: uuid.NewString(), TenantID: tenantID, InvoiceType: req.InvoiceType, ContactID: req.ContactID,
		MatterID: req.MatterID, IssueDate: req.IssueDate, DueDate: req.DueDate, Currency: strings.ToUpper(strings.TrimSpace(req.Currency)),
		ExchangeRate: req.ExchangeRate, Status: StatusDraft, Reference: req.Reference, Notes: req.Notes,
		CreatedAt: now, CreatedBy: userID, UpdatedAt: now,
	}
	if inv.MatterID != nil && *inv.MatterID == "" {
		inv.MatterID = nil
	}
	if inv.IssueDate.IsZero() {
		inv.IssueDate = now
	}
	inv.IssueDate = calendarDay(inv.IssueDate)
	if inv.DueDate.IsZero() {
		days, err := s.paymentTermsDays(ctx, schema, tenantID, inv.ContactID)
		if err != nil {
			return nil, err
		}
		inv.DueDate = inv.IssueDate.AddDate(0, 0, days)
	}
	inv.DueDate = calendarDay(inv.DueDate)
	if inv.Currency == "" {
		settings, err := s.ledger.GetSettings(ctx, schema, tenantID)
		if err != nil {
			return nil, err
		}
		inv.Currency = settings.DefaultCurrency
	}
	if inv.ExchangeRate.IsZero() {
		inv.ExchangeRate = decimal.NewFromInt(1)
	}

	for i, rl := range req.Lines {
		treatment, err := NormalizeTaxTreatment(string(rl.TaxTreatment))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		q := taxcodes.Requested(rl.TaxCodeID, rl.TaxCode, rl.TaxRate)
		q.ContactID, q.Purchase, q.Date = inv.ContactID, inv.InvoiceType.IsPayablesSide(), inv.IssueDate
		if rl.AccountID != nil {
			q.AccountID = *rl.AccountID
		}
		tax, err := s.taxes.ResolveLine(ctx, schema, tenantID, q)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		line := InvoiceLine{
			ID: uuid.NewString(), TenantID: tenantID, InvoiceID: inv.ID, Description: rl.Description, Quantity: rl.Quantity,
			Unit: rl.Unit, UnitPrice: rl.UnitPrice, DiscountPercent: rl.DiscountPercent, TaxRate: tax.Rate,
			TaxTreatment: treatment, AccountID: rl.AccountID, TaxCodeID: &tax.Code.ID,
		}
		if inv.InvoiceType.IsPayablesSide() {
			percent := tax.Code.ITCPercent
			line.ITCPercent = &percent
		}
		inv.Lines = append(inv.Lines, line)
	}
	if err := inv.Validate(); err != nil {
		return nil, err
	}
	inv.Calculate()

	if !scheduled {
		if err := s.lockWritableMatter(ctx, schema, tenantID, userID, inv.MatterID); err != nil {
			return nil, err
		}
	}
	if err := s.insert(ctx, schema, inv); err != nil {
		return nil, err
	}
	return inv, nil
}

// Get returns a document with its lines, or ErrNotFound when the actor cannot see its matter.
func (s *Service) Get(ctx context.Context, schema, tenantID, userID, id string) (*Invoice, error) {
	inv, err := s.GetSummary(ctx, schema, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	return inv, s.loadLines(ctx, schema, inv)
}

// GetSummary reads one visible invoice without loading its lines.
func (s *Service) GetSummary(ctx context.Context, schema, tenantID, userID, id string) (*Invoice, error) {
	q, err := s.table(ctx, schema, "invoices")
	if err != nil {
		return nil, err
	}
	if q, err = s.visible(ctx, q, schema, tenantID, userID); err != nil {
		return nil, err
	}
	var inv Invoice
	err = q.Where("id = ? AND tenant_id = ?", id, tenantID).Take(&inv).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get invoice: %w", err)
	}
	return &inv, nil
}

// List returns the actor's visible documents, newest first, without lines.
func (s *Service) List(ctx context.Context, schema, tenantID, userID string, f InvoiceFilter) ([]Invoice, error) {
	q, err := s.table(ctx, schema, "invoices")
	if err != nil {
		return nil, err
	}
	if q, err = s.visible(ctx, q, schema, tenantID, userID); err != nil {
		return nil, err
	}
	q = q.Where("tenant_id = ?", tenantID)
	if f.InvoiceType != "" {
		q = q.Where("invoice_type = ?", f.InvoiceType)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.MatterID != "" {
		q = q.Where("matter_id = ?", f.MatterID)
	}
	if f.ContactID != "" {
		q = q.Where("contact_id = ?", f.ContactID)
	}
	if f.FromDate != nil {
		q = q.Where("issue_date >= ?", *f.FromDate)
	}
	if f.ToDate != nil {
		q = q.Where("issue_date <= ?", *f.ToDate)
	}
	if f.Search != "" {
		p := database.ContainsPattern(f.Search)
		q = q.Where("invoice_number ILIKE ? OR reference ILIKE ?", p, p)
	}
	out := []Invoice{}
	if err := q.Order("issue_date DESC, invoice_number DESC").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("list invoices: %w", err)
	}
	return out, nil
}

// Send issues a draft and posts it to the ledger. The row lock makes two concurrent sends post once.
func (s *Service) Send(ctx context.Context, schema, tenantID, userID, id string) (*Invoice, error) {
	inv, err := s.lock(ctx, schema, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	if inv.Status != StatusDraft {
		return nil, conflict("only a draft can be sent; this document is %s", inv.Status)
	}
	values := map[string]any{"status": StatusSent}
	if !inv.Total.IsZero() {
		entryID, err := s.post(ctx, schema, userID, inv)
		if err != nil {
			return nil, err
		}
		values["journal_entry_id"] = entryID
	}
	if err := s.update(ctx, schema, tenantID, id, values); err != nil {
		return nil, err
	}
	return s.Get(ctx, schema, tenantID, userID, id)
}

// Void voids a document and reverses its ledger posting. Paid or credited documents are refused.
func (s *Service) Void(ctx context.Context, schema, tenantID, userID, id string) (*Invoice, error) {
	inv, err := s.lock(ctx, schema, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	if inv.Status == StatusVoided {
		return nil, conflict("document is already voided")
	}
	applied, err := s.activeApplications(ctx, schema, tenantID, id)
	if err != nil {
		return nil, err
	}
	if len(applied) > 0 {
		return nil, conflict("credits are applied to or from this document; unapply them before voiding")
	}
	if !inv.AmountPaid.IsZero() {
		return nil, conflict("a document with payments cannot be voided")
	}
	if err := s.update(ctx, schema, tenantID, id, map[string]any{"status": StatusVoided}); err != nil {
		return nil, err
	}
	if inv.JournalEntryID != nil {
		if _, err := s.ledger.VoidJournalEntry(ctx, schema, tenantID, *inv.JournalEntryID, userID, voidReason); err != nil {
			return nil, fmt.Errorf("reverse invoice journal entry: %w", err)
		}
	}
	return s.Get(ctx, schema, tenantID, userID, id)
}

// Settle adds amount to a sent document's amount_paid under its row and matter locks; a negative
// amount undoes an earlier settlement. check sees the locked document first and may refuse it.
func (s *Service) Settle(ctx context.Context, schema, tenantID, userID, id string, amount decimal.Decimal, check func(*Invoice) error) error {
	inv, err := s.lock(ctx, schema, tenantID, userID, id)
	if err != nil {
		return err
	}
	if err := check(inv); err != nil {
		return err
	}
	paid := inv.AmountPaid.Add(amount)
	switch {
	case amount.IsPositive() && !appliable(inv.Status):
		return conflict("%s in status %s cannot receive a payment", inv.InvoiceNumber, inv.Status)
	case paid.GreaterThan(inv.Total):
		return conflict("%s exceeds the %s outstanding on %s", amount, inv.Total.Sub(inv.AmountPaid), inv.InvoiceNumber)
	case paid.IsNegative():
		return conflict("%s has less paid than the %s being undone", inv.InvoiceNumber, amount.Neg())
	}
	return s.update(ctx, schema, tenantID, id, map[string]any{"amount_paid": paid, "status": statusAfterPayment(inv, paid)})
}

// statusAfterPayment is the status a sent document takes once paid is settled against it.
func statusAfterPayment(inv *Invoice, paid decimal.Decimal) InvoiceStatus {
	switch {
	case paid.GreaterThanOrEqual(inv.Total):
		return StatusPaid
	case paid.IsPositive():
		return StatusPartiallyPaid
	case calendarDay(time.Now()).After(inv.DueDate):
		return StatusOverdue
	default:
		return StatusSent
	}
}

// calendarDay keeps the date as given and drops the time, so a date means the same day everywhere.
func calendarDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
