package invoicing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func appliable(status InvoiceStatus) bool {
	return status == StatusSent || status == StatusPartiallyPaid || status == StatusOverdue
}

// ApplyCredit uses a credit note's remaining balance to pay down invoices of the same contact and
// currency. The ledger is untouched: the credit note's own entry already moved the control account.
// A repeated RequestID returns the first response; reusing it with a different body is refused.
func (s *Service) ApplyCredit(ctx context.Context, schema, tenantID, userID, creditNoteID string, req *ApplyCreditRequest) ([]CreditApplication, error) {
	for i := range req.Allocations {
		if id, err := uuid.Parse(req.Allocations[i].InvoiceID); err == nil {
			req.Allocations[i].InvoiceID = id.String()
		}
	}
	if req.RequestID == "" {
		return s.applyCredit(ctx, schema, tenantID, userID, creditNoteID, req)
	}
	if _, err := uuid.Parse(req.RequestID); err != nil {
		return nil, invalid("request_id must be a UUID")
	}
	requests, err := s.table(ctx, schema, "credit_application_requests")
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(struct {
		CreditID    string
		UserID      string
		Allocations []CreditAllocation
	}{creditNoteID, userID, req.Allocations})
	if err != nil {
		return nil, err
	}
	// A concurrent claim of the same key waits here until the first transaction ends.
	claim := requests.Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{
		"tenant_id": tenantID, "request_id": req.RequestID, "payload": string(payload),
	})
	if claim.Error != nil {
		return nil, fmt.Errorf("claim credit request: %w", claim.Error)
	}
	row := func() *gorm.DB {
		q, _ := s.table(ctx, schema, "credit_application_requests")
		return q.Where("tenant_id = ? AND request_id = ?", tenantID, req.RequestID)
	}
	if claim.RowsAffected == 0 {
		var saved struct {
			Matches      bool
			Applications *string
		}
		if err := row().Select("payload = ?::jsonb AS matches, applications::text AS applications", string(payload)).Take(&saved).Error; err != nil {
			return nil, fmt.Errorf("read credit request: %w", err)
		}
		if !saved.Matches || saved.Applications == nil {
			return nil, ErrCreditRequestReuse
		}
		var out []CreditApplication
		return out, json.Unmarshal([]byte(*saved.Applications), &out)
	}
	out, err := s.applyCredit(ctx, schema, tenantID, userID, creditNoteID, req)
	if err != nil {
		return nil, err
	}
	result, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if err := row().Update("applications", string(result)).Error; err != nil {
		return nil, fmt.Errorf("save credit request: %w", err)
	}
	return out, nil
}

func (s *Service) applyCredit(ctx context.Context, schema, tenantID, userID, creditNoteID string, req *ApplyCreditRequest) ([]CreditApplication, error) {
	if len(req.Allocations) == 0 {
		return nil, invalid("at least one allocation is required")
	}
	ids := []string{creditNoteID}
	seen := map[string]bool{}
	for i := range req.Allocations {
		id, err := uuid.Parse(req.Allocations[i].InvoiceID)
		if err != nil {
			return nil, invalid("allocation %d: invoice_id must be a UUID", i+1)
		}
		// Canonical form, so two spellings of one ID cannot pass the duplicate check.
		req.Allocations[i].InvoiceID = id.String()
		a := req.Allocations[i]
		if seen[a.InvoiceID] || a.InvoiceID == creditNoteID {
			return nil, invalid("allocation %d: invoice listed more than once", i+1)
		}
		seen[a.InvoiceID] = true
		if !a.Amount.IsPositive() {
			return nil, invalid("allocation %d: amount must be greater than zero", i+1)
		}
		if !a.Amount.Equal(a.Amount.Round(2)) {
			return nil, invalid("allocation %d: amount must have at most 2 decimal places", i+1)
		}
		ids = append(ids, a.InvoiceID)
	}
	docs, err := s.lockAll(ctx, schema, tenantID, userID, ids...)
	if err != nil {
		return nil, err
	}
	credit := docs[creditNoteID]
	if !credit.InvoiceType.IsCreditNote() {
		return nil, conflict("document is not a credit note")
	}
	if !appliable(credit.Status) {
		return nil, conflict("a credit note in status %s cannot be applied", credit.Status)
	}
	target, targetName := InvoiceTypeSales, "sales invoice"
	if credit.InvoiceType == InvoiceTypePurchaseCreditNote {
		target, targetName = InvoiceTypePurchase, "purchase bill"
	}

	now := time.Now()
	total := decimal.Zero
	applications := make([]CreditApplication, 0, len(req.Allocations))
	for i, a := range req.Allocations {
		inv := docs[a.InvoiceID]
		switch {
		case inv.InvoiceType != target:
			return nil, conflict("allocation %d: this credit note can only be applied to a %s", i+1, targetName)
		case inv.ContactID != credit.ContactID:
			return nil, conflict("allocation %d: %s belongs to a different contact", i+1, inv.InvoiceNumber)
		case inv.Currency != credit.Currency:
			return nil, conflict("allocation %d: %s is in %s but the credit note is in %s", i+1, inv.InvoiceNumber, inv.Currency, credit.Currency)
		case !appliable(inv.Status):
			return nil, conflict("allocation %d: %s in status %s cannot receive a credit", i+1, inv.InvoiceNumber, inv.Status)
		}
		if outstanding := inv.Total.Sub(inv.AmountPaid); a.Amount.GreaterThan(outstanding) {
			return nil, conflict("allocation %d: %s exceeds the %s outstanding on %s", i+1, a.Amount, outstanding, inv.InvoiceNumber)
		}
		total = total.Add(a.Amount)
		paid := inv.AmountPaid.Add(a.Amount)
		if err := s.update(ctx, schema, tenantID, inv.ID, map[string]any{"amount_paid": paid, "status": statusAfterPayment(inv, paid)}); err != nil {
			return nil, err
		}
		by := userID
		applications = append(applications, CreditApplication{ID: uuid.NewString(), TenantID: tenantID, CreditNoteID: credit.ID,
			InvoiceID: inv.ID, Amount: a.Amount, AppliedAt: now, AppliedBy: &by})
	}
	if remaining := credit.Total.Sub(credit.AmountPaid); total.GreaterThan(remaining) {
		return nil, conflict("allocations total %s but the credit note has only %s left", total, remaining)
	}
	paid := credit.AmountPaid.Add(total)
	if err := s.update(ctx, schema, tenantID, credit.ID, map[string]any{"amount_paid": paid, "status": statusAfterPayment(credit, paid)}); err != nil {
		return nil, err
	}
	table, err := s.table(ctx, schema, "credit_note_applications")
	if err != nil {
		return nil, err
	}
	if err := table.Create(&applications).Error; err != nil {
		return nil, fmt.Errorf("record credit applications: %w", err)
	}
	return applications, nil
}

// UnapplyCredit reverses an application and restores both balances. The row stays, marked reversed.
func (s *Service) UnapplyCredit(ctx context.Context, schema, tenantID, userID, applicationID string) (*CreditApplication, error) {
	table, err := s.table(ctx, schema, "credit_note_applications")
	if err != nil {
		return nil, err
	}
	var app CreditApplication
	err = table.Where("id = ? AND tenant_id = ?", applicationID, tenantID).Take(&app).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get credit application: %w", err)
	}
	docs, err := s.lockAll(ctx, schema, tenantID, userID, app.CreditNoteID, app.InvoiceID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	table, _ = s.table(ctx, schema, "credit_note_applications")
	res := table.Where("id = ? AND tenant_id = ? AND reversed_at IS NULL", applicationID, tenantID).
		Updates(map[string]any{"reversed_at": now, "reversed_by": userID})
	if res.Error != nil {
		return nil, fmt.Errorf("reverse credit application: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, conflict("credit application is already reversed")
	}
	for _, doc := range docs {
		paid := doc.AmountPaid.Sub(app.Amount)
		if paid.IsNegative() {
			return nil, ErrCreditConflict
		}
		if err := s.update(ctx, schema, tenantID, doc.ID, map[string]any{"amount_paid": paid, "status": statusAfterPayment(doc, paid)}); err != nil {
			return nil, err
		}
	}
	app.ReversedAt, app.ReversedBy = &now, &userID
	return &app, nil
}

// ListCreditApplications returns the applications to or from a document the actor can see.
func (s *Service) ListCreditApplications(ctx context.Context, schema, tenantID, userID, id string, includeReversed bool) ([]CreditApplication, error) {
	if _, err := s.Get(ctx, schema, tenantID, userID, id); err != nil {
		return nil, err
	}
	table, err := s.table(ctx, schema, "credit_note_applications")
	if err != nil {
		return nil, err
	}
	q := table.Where("tenant_id = ? AND (credit_note_id = ? OR invoice_id = ?)", tenantID, id, id)
	if !includeReversed {
		q = q.Where("reversed_at IS NULL")
	}
	var apps []CreditApplication
	if err := q.Order("applied_at, id").Find(&apps).Error; err != nil {
		return nil, fmt.Errorf("list credit applications: %w", err)
	}
	// The counterpart document may sit on a matter the actor cannot see; drop those rows.
	others := make([]string, 0, len(apps))
	for _, a := range apps {
		others = append(others, a.CreditNoteID, a.InvoiceID)
	}
	out := []CreditApplication{}
	if len(apps) == 0 {
		return out, nil
	}
	docs, err := s.table(ctx, schema, "invoices")
	if err != nil {
		return nil, err
	}
	if docs, err = s.visible(ctx, docs, schema, tenantID, userID); err != nil {
		return nil, err
	}
	var visibleIDs []string
	if err := docs.Where("tenant_id = ? AND id IN ?", tenantID, others).Pluck("id", &visibleIDs).Error; err != nil {
		return nil, fmt.Errorf("check credit application visibility: %w", err)
	}
	seen := make(map[string]bool, len(visibleIDs))
	for _, id := range visibleIDs {
		seen[id] = true
	}
	for _, a := range apps {
		if seen[a.CreditNoteID] && seen[a.InvoiceID] {
			out = append(out, a)
		}
	}
	return out, nil
}

func (s *Service) activeApplications(ctx context.Context, schema, tenantID, id string) ([]CreditApplication, error) {
	table, err := s.table(ctx, schema, "credit_note_applications")
	if err != nil {
		return nil, err
	}
	var out []CreditApplication
	err = table.Where("tenant_id = ? AND (credit_note_id = ? OR invoice_id = ?) AND reversed_at IS NULL", tenantID, id, id).Find(&out).Error
	return out, err
}
