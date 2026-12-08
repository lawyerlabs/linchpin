package quotes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// Service provides quote operations on the caller's (host ledger) transaction.
type Service struct {
	db     *gorm.DB
	ledger *accounting.Service
	inv    *invoicing.Service
	taxes  taxcodes.LineResolver
}

func NewService(tx *gorm.DB, ledger *accounting.Service, inv *invoicing.Service, taxes taxcodes.LineResolver) *Service {
	return &Service{db: tx, ledger: ledger, inv: inv, taxes: taxes}
}

func (s *Service) table(ctx context.Context, schema, name string) (*gorm.DB, error) {
	return database.TenantTable(s.db.WithContext(ctx), schema, name)
}

// visible restricts a quotes query to documents with no matter or a matter the actor can see.
func (s *Service) visible(ctx context.Context, q *gorm.DB, schema, tenantID, userID string) (*gorm.DB, error) {
	if userID == "" {
		return nil, errors.New("quote access requires an actor")
	}
	ids, err := contacts.NewGORMRepository(s.db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	return q.Where("matter_id IS NULL OR matter_id IN (?)", ids), nil
}

func (s *Service) lockWritableMatter(ctx context.Context, schema, tenantID, userID string, matterID *string) error {
	if matterID == nil {
		return nil
	}
	err := contacts.NewGORMRepository(s.db).LockWritableMatter(ctx, schema, tenantID, *matterID, userID)
	if errors.Is(err, contacts.ErrMatterNotFound) {
		return ErrNotFound
	}
	return err
}

func (s *Service) loadLines(ctx context.Context, schema string, q *Quote) error {
	t, err := s.table(ctx, schema, "quote_lines")
	if err != nil {
		return err
	}
	if err := t.Where("quote_id = ? AND tenant_id = ?", q.ID, q.TenantID).Order("line_number").Find(&q.Lines).Error; err != nil {
		return fmt.Errorf("get quote lines: %w", err)
	}
	return nil
}

func (s *Service) lock(ctx context.Context, schema, tenantID, userID, id string) (*Quote, error) {
	t, err := s.table(ctx, schema, "quotes")
	if err != nil {
		return nil, err
	}
	t, err = s.visible(ctx, t, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var q Quote
	err = t.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ?", id, tenantID).Take(&q).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock quote: %w", err)
	}
	if err := s.lockWritableMatter(ctx, schema, tenantID, userID, q.MatterID); err != nil {
		return nil, err
	}
	return &q, s.loadLines(ctx, schema, &q)
}

func (s *Service) buildLines(ctx context.Context, schema, tenantID string, q *Quote, reqLines []CreateQuoteLineRequest) ([]QuoteLine, error) {
	out := make([]QuoteLine, 0, len(reqLines))
	for i, rl := range reqLines {
		line := QuoteLine{
			ID:              uuid.NewString(),
			TenantID:        tenantID,
			QuoteID:         q.ID,
			LineNumber:      i + 1,
			Description:     rl.Description,
			Quantity:        rl.Quantity,
			Unit:            rl.Unit,
			UnitPrice:       rl.UnitPrice,
			DiscountPercent: rl.DiscountPercent,
			TaxRate:         rl.TaxRate,
		}
		lq := taxcodes.Requested(rl.TaxCodeID, rl.TaxCode, rl.TaxRate)
		lq.ContactID, lq.Date = q.ContactID, q.QuoteDate
		tax, err := s.taxes.ResolveLine(ctx, schema, tenantID, lq)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		line.TaxRate, line.TaxCodeID = tax.Rate, &tax.Code.ID
		line.Calculate()
		out = append(out, line)
	}
	return out, nil
}

func (s *Service) nextNumber(ctx context.Context, schema, tenantID string) (string, error) {
	t, err := s.table(ctx, schema, "quotes")
	if err != nil {
		return "", err
	}
	// advisory lock serializes number generation per tenant
	if err := s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 1))", tenantID+":quote").Error; err != nil {
		return "", err
	}
	var digits string
	if err := t.Select("GREATEST(1, COALESCE(MAX(CASE WHEN quote_number ~ ? THEN substring(quote_number FROM ?)::numeric ELSE 0 END), 0) + 1)::text",
		"Q-[0-9]+$", "Q-([0-9]+)$").
		Where("tenant_id = ?", tenantID).Scan(&digits).Error; err != nil {
		return "", fmt.Errorf("generate quote number: %w", err)
	}
	for len(digits) < 5 {
		digits = "0" + digits
	}
	return "Q-" + digits, nil
}

// Create creates a draft quote.
func (s *Service) Create(ctx context.Context, schema, tenantID, userID string, req *CreateQuoteRequest) (*Quote, error) {
	if _, err := uuid.Parse(req.ContactID); err != nil {
		return nil, invalid("contact_id must be a valid UUID")
	}
	now := time.Now()
	q := &Quote{
		ID:           uuid.NewString(),
		TenantID:     tenantID,
		ContactID:    req.ContactID,
		MatterID:     req.MatterID,
		QuoteDate:    req.QuoteDate,
		ValidUntil:   req.ValidUntil,
		Status:       QuoteStatusDraft,
		Currency:     strings.ToUpper(strings.TrimSpace(req.Currency)),
		ExchangeRate: req.ExchangeRate,
		Notes:        req.Notes,
		CreatedAt:    now,
		CreatedBy:    userID,
		UpdatedAt:    now,
	}
	if q.MatterID != nil && *q.MatterID == "" {
		q.MatterID = nil
	}
	if q.QuoteDate.IsZero() {
		q.QuoteDate = now
	}
	if q.Currency == "" {
		cur, err := s.ledger.GetDefaultCurrency(ctx, schema, tenantID)
		if err != nil {
			return nil, err
		}
		q.Currency = cur
	}
	if q.ExchangeRate.IsZero() {
		q.ExchangeRate = decimal.NewFromInt(1)
	}

	lines, err := s.buildLines(ctx, schema, tenantID, q, req.Lines)
	if err != nil {
		return nil, err
	}
	q.Lines = lines
	q.Calculate()
	if err := q.Validate(); err != nil {
		return nil, err
	}

	if err := s.lockWritableMatter(ctx, schema, tenantID, userID, q.MatterID); err != nil {
		return nil, err
	}

	num, err := s.nextNumber(ctx, schema, tenantID)
	if err != nil {
		return nil, err
	}
	q.QuoteNumber = num

	t, err := s.table(ctx, schema, "quotes")
	if err != nil {
		return nil, err
	}
	if err := t.Create(q).Error; err != nil {
		return nil, fmt.Errorf("insert quote: %w", err)
	}
	if len(q.Lines) > 0 {
		lt, err := s.table(ctx, schema, "quote_lines")
		if err != nil {
			return nil, err
		}
		if err := lt.Create(&q.Lines).Error; err != nil {
			return nil, fmt.Errorf("insert quote lines: %w", err)
		}
	}
	return q, nil
}

// Get returns the quote with lines, or ErrNotFound if invisible.
func (s *Service) Get(ctx context.Context, schema, tenantID, userID, id string) (*Quote, error) {
	t, err := s.table(ctx, schema, "quotes")
	if err != nil {
		return nil, err
	}
	t, err = s.visible(ctx, t, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var q Quote
	err = t.Where("id = ? AND tenant_id = ?", id, tenantID).Take(&q).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get quote: %w", err)
	}
	return &q, s.loadLines(ctx, schema, &q)
}

// List returns quotes visible to the actor, without lines.
func (s *Service) List(ctx context.Context, schema, tenantID, userID string, f QuoteFilter) ([]Quote, error) {
	t, err := s.table(ctx, schema, "quotes")
	if err != nil {
		return nil, err
	}
	t, err = s.visible(ctx, t, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	t = t.Where("tenant_id = ?", tenantID)
	if f.Status != "" {
		t = t.Where("status = ?", f.Status)
	}
	if f.ContactID != "" {
		t = t.Where("contact_id = ?", f.ContactID)
	}
	if f.MatterID != "" {
		t = t.Where("matter_id = ?", f.MatterID)
	}
	var out []Quote
	if err := t.Order("quote_date DESC, quote_number DESC").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("list quotes: %w", err)
	}
	return out, nil
}

// Update replaces a draft quote's fields and lines.
func (s *Service) Update(ctx context.Context, schema, tenantID, userID, id string, req *UpdateQuoteRequest) (*Quote, error) {
	existing, err := s.lock(ctx, schema, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	if existing.Status != QuoteStatusDraft {
		return nil, fmt.Errorf("%w: only DRAFT quotes can be updated", ErrStateConflict)
	}

	existing.ContactID = req.ContactID
	existing.MatterID = req.MatterID
	if existing.MatterID != nil && *existing.MatterID == "" {
		existing.MatterID = nil
	}
	existing.QuoteDate = req.QuoteDate
	existing.ValidUntil = req.ValidUntil
	existing.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))
	existing.ExchangeRate = req.ExchangeRate
	existing.Notes = req.Notes
	existing.UpdatedAt = time.Now()

	if existing.Currency == "" {
		cur, err := s.ledger.GetDefaultCurrency(ctx, schema, tenantID)
		if err != nil {
			return nil, err
		}
		existing.Currency = cur
	}
	if existing.ExchangeRate.IsZero() {
		existing.ExchangeRate = decimal.NewFromInt(1)
	}

	lines, err := s.buildLines(ctx, schema, tenantID, existing, req.Lines)
	if err != nil {
		return nil, err
	}
	existing.Lines = lines
	existing.Calculate()
	if err := existing.Validate(); err != nil {
		return nil, err
	}

	t, err := s.table(ctx, schema, "quotes")
	if err != nil {
		return nil, err
	}
	if err := t.Where("id = ? AND tenant_id = ?", existing.ID, tenantID).Updates(map[string]any{
		"contact_id":    existing.ContactID,
		"matter_id":     existing.MatterID,
		"quote_date":    existing.QuoteDate,
		"valid_until":   existing.ValidUntil,
		"currency":      existing.Currency,
		"exchange_rate": existing.ExchangeRate,
		"subtotal":      existing.Subtotal,
		"vat_amount":    existing.TaxAmount,
		"total":         existing.Total,
		"notes":         existing.Notes,
		"updated_at":    existing.UpdatedAt,
	}).Error; err != nil {
		return nil, fmt.Errorf("update quote: %w", err)
	}

	lt, err := s.table(ctx, schema, "quote_lines")
	if err != nil {
		return nil, err
	}
	if err := lt.Where("quote_id = ? AND tenant_id = ?", existing.ID, tenantID).Delete(&QuoteLine{}).Error; err != nil {
		return nil, fmt.Errorf("delete quote lines: %w", err)
	}
	if len(existing.Lines) > 0 {
		if err := lt.Create(&existing.Lines).Error; err != nil {
			return nil, fmt.Errorf("insert quote lines: %w", err)
		}
	}
	return existing, nil
}

func (s *Service) updateStatus(ctx context.Context, schema, tenantID, userID, id string, allowed []QuoteStatus, next QuoteStatus) (*Quote, error) {
	q, err := s.lock(ctx, schema, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	ok := false
	for _, a := range allowed {
		if q.Status == a {
			ok = true
			break
		}
	}
	if !ok {
		return nil, fmt.Errorf("%w: cannot transition from %s to %s", ErrStateConflict, q.Status, next)
	}
	t, err := s.table(ctx, schema, "quotes")
	if err != nil {
		return nil, err
	}
	if err := t.Where("id = ? AND tenant_id = ?", id, tenantID).Updates(map[string]any{
		"status":     string(next),
		"updated_at": time.Now(),
	}).Error; err != nil {
		return nil, fmt.Errorf("update quote status: %w", err)
	}
	q.Status = next
	return q, nil
}

func (s *Service) Send(ctx context.Context, schema, tenantID, userID, id string) (*Quote, error) {
	return s.updateStatus(ctx, schema, tenantID, userID, id, []QuoteStatus{QuoteStatusDraft}, QuoteStatusSent)
}

func (s *Service) Accept(ctx context.Context, schema, tenantID, userID, id string) (*Quote, error) {
	return s.updateStatus(ctx, schema, tenantID, userID, id, []QuoteStatus{QuoteStatusDraft, QuoteStatusSent}, QuoteStatusAccepted)
}

func (s *Service) Reject(ctx context.Context, schema, tenantID, userID, id string) (*Quote, error) {
	return s.updateStatus(ctx, schema, tenantID, userID, id, []QuoteStatus{QuoteStatusDraft, QuoteStatusSent}, QuoteStatusRejected)
}

// ConvertToInvoice converts an accepted quote to a SALES invoice exactly once.
// Concurrent calls produce one invoice; a failure leaves the quote unconverted.
func (s *Service) ConvertToInvoice(ctx context.Context, schema, tenantID, userID, id string, req invoicing.CreateInvoiceRequest) (*Quote, *invoicing.Invoice, error) {
	q, err := s.lock(ctx, schema, tenantID, userID, id)
	if err != nil {
		return nil, nil, err
	}
	if q.ConvertedToInvoiceID != nil {
		return nil, nil, ErrAlreadyConverted
	}
	if q.Status != QuoteStatusAccepted {
		return nil, nil, ErrNotAccepted
	}

	// Fill invoice from quote lines if the caller left them empty.
	if len(req.Lines) == 0 {
		req.Lines = make([]invoicing.CreateInvoiceLineRequest, len(q.Lines))
		for i, l := range q.Lines {
			req.Lines[i] = invoicing.CreateInvoiceLineRequest{
				Description:     l.Description,
				Quantity:        l.Quantity,
				Unit:            l.Unit,
				UnitPrice:       l.UnitPrice,
				DiscountPercent: l.DiscountPercent,
				TaxRate:         l.TaxRate,
				TaxCodeID:       l.TaxCodeID,
			}
		}
	}
	req.InvoiceType = invoicing.InvoiceTypeSales
	req.ContactID = q.ContactID
	req.MatterID = q.MatterID
	if req.Currency == "" {
		req.Currency = q.Currency
	}
	if req.ExchangeRate.IsZero() {
		req.ExchangeRate = q.ExchangeRate
	}
	if req.Notes == "" {
		req.Notes = q.Notes
	}

	inv, err := s.inv.Create(ctx, schema, tenantID, userID, &req)
	if err != nil {
		return nil, nil, fmt.Errorf("create invoice from quote: %w", err)
	}

	t, err := s.table(ctx, schema, "quotes")
	if err != nil {
		return nil, nil, err
	}
	if err := t.Where("id = ? AND tenant_id = ?", q.ID, tenantID).Updates(map[string]any{
		"status":                  string(QuoteStatusConverted),
		"converted_to_invoice_id": inv.ID,
		"updated_at":              time.Now(),
	}).Error; err != nil {
		return nil, nil, fmt.Errorf("mark quote converted: %w", err)
	}
	q.Status = QuoteStatusConverted
	q.ConvertedToInvoiceID = &inv.ID
	return q, inv, nil
}
