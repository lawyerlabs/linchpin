package payments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// Service runs payments inside one host ledger transaction. The ledger and invoicing services must
// be built on the same transaction, so a payment, its journal entry and invoice balances commit together.
type Service struct {
	db       *gorm.DB
	ledger   *accounting.Service
	invoices *invoicing.Service
}

// NewService binds payments to the transaction tx and the services built on it.
func NewService(tx *gorm.DB, ledger *accounting.Service, invoices *invoicing.Service) *Service {
	return &Service{db: tx, ledger: ledger, invoices: invoices}
}

// Create records a payment, posts it, and settles its allocations. A repeated RequestID from the
// same user with the same body returns the first payment; any other reuse is refused.
func (s *Service) Create(ctx context.Context, schema, tenantID, userID string, req *CreateRequest) (*Payment, error) {
	if !req.PaymentType.valid() {
		return nil, invalid("payment_type must be RECEIVED or MADE")
	}
	if err := checkAmount("amount", req.Amount); err != nil {
		return nil, err
	}
	if req.ContactID != nil && *req.ContactID == "" {
		req.ContactID = nil
	}
	if req.ContactID != nil {
		id, err := uuid.Parse(*req.ContactID)
		if err != nil {
			return nil, invalid("contact_id must be a valid UUID")
		}
		canonical := id.String()
		req.ContactID = &canonical
	}
	req.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))
	if req.Currency == "" {
		settings, err := s.ledger.GetSettings(ctx, schema, tenantID)
		if err != nil {
			return nil, err
		}
		req.Currency = settings.DefaultCurrency
	}
	if req.ExchangeRate.IsZero() {
		req.ExchangeRate = decimal.NewFromInt(1)
	}
	if !req.ExchangeRate.IsPositive() {
		return nil, invalid("exchange_rate must be positive")
	}
	if req.PaymentDate.IsZero() {
		req.PaymentDate = time.Now()
	}
	req.PaymentDate = calendarDay(req.PaymentDate)
	total := decimal.Zero
	seen := map[string]bool{}
	for i := range req.Allocations {
		a := &req.Allocations[i]
		id, err := uuid.Parse(a.InvoiceID)
		if err != nil {
			return nil, invalid("allocation %d: invoice_id must be a UUID", i+1)
		}
		a.InvoiceID = id.String()
		if seen[a.InvoiceID] {
			return nil, invalid("allocation %d: invoice listed more than once", i+1)
		}
		seen[a.InvoiceID] = true
		if err := checkAmount(fmt.Sprintf("allocation %d: amount", i+1), a.Amount); err != nil {
			return nil, err
		}
		total = total.Add(a.Amount)
	}
	if total.GreaterThan(req.Amount) {
		return nil, invalid("allocations total %s but the payment is %s", total, req.Amount)
	}

	now := time.Now()
	p := &Payment{
		ID: uuid.NewString(), TenantID: tenantID, PaymentType: req.PaymentType, ContactID: req.ContactID,
		PaymentDate: req.PaymentDate, Amount: req.Amount, Currency: req.Currency, ExchangeRate: req.ExchangeRate,
		BaseAmount: req.Amount.Mul(req.ExchangeRate).Round(2), PaymentMethod: strings.TrimSpace(req.PaymentMethod),
		Reference: strings.TrimSpace(req.Reference), Notes: req.Notes, CreatedAt: now, CreatedBy: userID,
		Allocations: []Allocation{},
	}
	if req.RequestID != "" {
		existing, err := s.claim(ctx, schema, tenantID, userID, p.ID, req)
		if err != nil || existing != "" {
			if err != nil {
				return nil, err
			}
			return s.Get(ctx, schema, tenantID, userID, existing)
		}
	}
	if p.ContactID != nil {
		if _, err := contacts.NewGORMRepository(s.db).GetByID(ctx, schema, tenantID, *p.ContactID); err != nil {
			if errors.Is(err, contacts.ErrContactNotFound) {
				return nil, invalid("contact not found")
			}
			return nil, err
		}
	}

	// Settle in invoice ID order, so concurrent multi-invoice payments cannot deadlock.
	allocs := append([]AllocationRequest(nil), req.Allocations...)
	sort.Slice(allocs, func(i, j int) bool { return allocs[i].InvoiceID < allocs[j].InvoiceID })
	for _, a := range allocs {
		if err := s.invoices.Settle(ctx, schema, tenantID, userID, a.InvoiceID, a.Amount, s.matches(p)); err != nil {
			return nil, err
		}
		effective := p.PaymentDate
		p.Allocations = append(p.Allocations, Allocation{ID: uuid.NewString(), TenantID: tenantID, PaymentID: p.ID,
			InvoiceID: a.InvoiceID, Amount: a.Amount, CreatedAt: now, EffectiveDate: &effective})
	}

	if err := s.insert(ctx, schema, p, req.BankAccount); err != nil {
		return nil, err
	}
	return p, nil
}

// claim records the request ID in the caller's transaction. It returns the earlier payment's ID on
// a matching replay. A concurrent claim of the same key waits here until the first transaction ends.
func (s *Service) claim(ctx context.Context, schema, tenantID, userID, paymentID string, req *CreateRequest) (string, error) {
	key, err := uuid.Parse(req.RequestID)
	if err != nil {
		return "", invalid("request_id must be a UUID")
	}
	body := *req
	body.RequestID = ""
	encoded, err := json.Marshal(struct {
		UserID  string
		Request CreateRequest
	}{userID, body})
	if err != nil {
		return "", err
	}
	fingerprint := sha256.Sum256(encoded)
	requests, err := s.table(ctx, schema, "payment_creation_requests")
	if err != nil {
		return "", err
	}
	res := requests.Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{
		"tenant_id": tenantID, "request_id": key.String(), "fingerprint": fingerprint[:], "payment_id": paymentID,
	})
	if res.Error != nil {
		return "", fmt.Errorf("claim payment request: %w", res.Error)
	}
	if res.RowsAffected == 1 {
		return "", nil
	}
	var saved struct {
		Fingerprint []byte
		PaymentID   string
	}
	requests, _ = s.table(ctx, schema, "payment_creation_requests")
	if err := requests.Select("fingerprint, payment_id").Where("tenant_id = ? AND request_id = ?", tenantID, key.String()).Take(&saved).Error; err != nil {
		return "", fmt.Errorf("read payment request: %w", err)
	}
	if !bytes.Equal(saved.Fingerprint, fingerprint[:]) {
		return "", ErrRequestReuse
	}
	return saved.PaymentID, nil
}

// matches refuses an invoice the payment cannot settle: received money pays sales invoices and paid
// money pays purchase bills, for the payment's contact and currency.
func (s *Service) matches(p *Payment) func(*invoicing.Invoice) error {
	return func(inv *invoicing.Invoice) error {
		want, name := invoicing.InvoiceTypeSales, "sales invoices"
		if p.PaymentType == PaymentTypeMade {
			want, name = invoicing.InvoiceTypePurchase, "purchase bills"
		}
		switch {
		case inv.InvoiceType != want:
			return conflict("a %s payment can only settle %s", p.PaymentType, name)
		case inv.Currency != p.Currency:
			return conflict("%s is in %s but the payment is in %s", inv.InvoiceNumber, inv.Currency, p.Currency)
		case p.ContactID == nil:
			contact := inv.ContactID
			p.ContactID = &contact // an allocated payment takes its invoices' contact
		case *p.ContactID != inv.ContactID:
			return conflict("%s belongs to a different contact", inv.InvoiceNumber)
		}
		return nil
	}
}

// insert numbers, posts and saves a new payment with its allocations.
func (s *Service) insert(ctx context.Context, schema string, p *Payment, bankAccount string) error {
	// Serialize generated numbers for this tenant and payment type.
	if err := s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", p.TenantID+":payment:"+string(p.PaymentType)).Error; err != nil {
		return err
	}
	number, err := s.nextNumber(ctx, schema, p.TenantID, p.PaymentType)
	if err != nil {
		return err
	}
	p.PaymentNumber = number
	// A reversal carries the voided original's reversal entry (or none, for an imported payment never posted).
	if p.ReversalOfPaymentID == nil {
		entryID, code, err := s.post(ctx, schema, p, bankAccount, p.CreatedBy)
		if err != nil {
			return err
		}
		p.JournalEntryID, p.BankAccount = &entryID, code
	}
	payments, err := s.table(ctx, schema, "payments")
	if err != nil {
		return err
	}
	if err := payments.Create(p).Error; err != nil {
		return fmt.Errorf("insert payment: %w", err)
	}
	return s.insertAllocations(ctx, schema, p.Allocations)
}

func (s *Service) insertAllocations(ctx context.Context, schema string, allocs []Allocation) error {
	if len(allocs) == 0 {
		return nil
	}
	table, err := s.table(ctx, schema, "payment_allocations")
	if err != nil {
		return err
	}
	if err := table.Create(&allocs).Error; err != nil {
		return fmt.Errorf("insert payment allocations: %w", err)
	}
	return nil
}

// Allocate settles part of a payment's unallocated amount against an invoice.
func (s *Service) Allocate(ctx context.Context, schema, tenantID, userID, paymentID string, req *AllocationRequest) (*Payment, error) {
	id, err := uuid.Parse(req.InvoiceID)
	if err != nil {
		return nil, invalid("invoice_id must be a UUID")
	}
	if err := checkAmount("amount", req.Amount); err != nil {
		return nil, err
	}
	p, err := s.lock(ctx, schema, tenantID, userID, paymentID)
	if err != nil {
		return nil, err
	}
	if p.ReversalOfPaymentID != nil || p.ReversedByPaymentID != nil {
		return nil, conflict("reversed payments and reversals cannot be allocated")
	}
	if left := p.Unallocated(); req.Amount.GreaterThan(left) {
		return nil, conflict("%s exceeds the unallocated %s on %s", req.Amount, left, p.PaymentNumber)
	}
	contact := p.ContactID
	if err := s.invoices.Settle(ctx, schema, tenantID, userID, id.String(), req.Amount, s.matches(p)); err != nil {
		return nil, err
	}
	if contact == nil && p.ContactID != nil {
		if err := s.update(ctx, schema, tenantID, p.ID, map[string]any{"contact_id": *p.ContactID}); err != nil {
			return nil, err
		}
	}
	now := time.Now()
	effective := calendarDay(now)
	if p.PaymentDate.After(effective) {
		effective = p.PaymentDate
	}
	alloc := Allocation{ID: uuid.NewString(), TenantID: tenantID, PaymentID: p.ID, InvoiceID: id.String(),
		Amount: req.Amount, CreatedAt: now, EffectiveDate: &effective}
	if err := s.insertAllocations(ctx, schema, []Allocation{alloc}); err != nil {
		return nil, err
	}
	p.Allocations = append(p.Allocations, alloc)
	return p, nil
}

// Reverse offsets a payment with a reversal of the opposite type: the journal entry is voided on
// the reversal date, the allocations are mirrored, and the invoices owe again.
func (s *Service) Reverse(ctx context.Context, schema, tenantID, userID, paymentID string, req *ReverseRequest) (*ReversalResult, error) {
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return nil, invalid("reason is required")
	}
	original, err := s.lock(ctx, schema, tenantID, userID, paymentID)
	if err != nil {
		return nil, err
	}
	if original.ReversalOfPaymentID != nil {
		return nil, conflict("a reversal cannot be reversed")
	}
	if original.ReversedByPaymentID != nil {
		return nil, conflict("payment is already reversed")
	}
	date := req.PaymentDate
	if date.IsZero() {
		date = time.Now()
	}
	date = calendarDay(date)
	if date.Before(original.PaymentDate) {
		return nil, invalid("payment_date cannot be before the original payment date")
	}

	now := time.Now()
	reference := strings.TrimSpace(req.Reference)
	if reference == "" {
		reference = "REVERSAL-" + original.PaymentNumber
	}
	notes := strings.TrimSpace(req.Notes)
	if notes == "" {
		notes = fmt.Sprintf("Reversal of %s: %s", original.PaymentNumber, reason)
	}
	of := original.ID
	reversal := &Payment{
		ID: uuid.NewString(), TenantID: tenantID, PaymentType: original.PaymentType.opposite(), ContactID: original.ContactID,
		PaymentDate: date, Amount: original.Amount, Currency: original.Currency, ExchangeRate: original.ExchangeRate,
		BaseAmount: original.BaseAmount, PaymentMethod: original.PaymentMethod, BankAccount: original.BankAccount,
		Reference: reference, Notes: notes, ReversalOfPaymentID: &of, ReversalReason: reason, CreatedAt: now, CreatedBy: userID,
		Allocations: []Allocation{},
	}
	// Unsettle in invoice ID order, matching Create.
	allocs := append([]Allocation(nil), original.Allocations...)
	sort.Slice(allocs, func(i, j int) bool { return allocs[i].InvoiceID < allocs[j].InvoiceID })
	for _, a := range allocs {
		if err := s.invoices.Settle(ctx, schema, tenantID, userID, a.InvoiceID, a.Amount.Neg(), func(*invoicing.Invoice) error { return nil }); err != nil {
			return nil, err
		}
		effective := date
		reversal.Allocations = append(reversal.Allocations, Allocation{ID: uuid.NewString(), TenantID: tenantID,
			PaymentID: reversal.ID, InvoiceID: a.InvoiceID, Amount: a.Amount, CreatedAt: now, EffectiveDate: &effective})
	}
	if original.JournalEntryID != nil {
		voided, err := s.ledger.VoidJournalEntryAt(ctx, schema, tenantID, *original.JournalEntryID, userID, "Payment reversal: "+reason, date)
		if err != nil {
			return nil, fmt.Errorf("reverse payment journal entry: %w", err)
		}
		reversal.JournalEntryID = &voided.ID
	}
	if err := s.insert(ctx, schema, reversal, ""); err != nil {
		return nil, err
	}
	if err := s.update(ctx, schema, tenantID, original.ID, map[string]any{
		"reversed_by_payment_id": reversal.ID, "reversed_at": now, "reversed_by": userID, "reversal_reason": reason,
	}); err != nil {
		return nil, err
	}
	original.ReversedByPaymentID, original.ReversedAt, original.ReversedBy, original.ReversalReason = &reversal.ID, &now, &userID, reason
	return &ReversalResult{OriginalPayment: original, ReversalPayment: reversal}, nil
}

// Get returns a visible payment with its allocations.
func (s *Service) Get(ctx context.Context, schema, tenantID, userID, id string) (*Payment, error) {
	return s.find(ctx, schema, tenantID, userID, id, false)
}

// lock is Get under a row lock held until the transaction ends.
func (s *Service) lock(ctx context.Context, schema, tenantID, userID, id string) (*Payment, error) {
	return s.find(ctx, schema, tenantID, userID, id, true)
}

func (s *Service) find(ctx context.Context, schema, tenantID, userID, id string, forUpdate bool) (*Payment, error) {
	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	if forUpdate {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var p Payment
	err = q.Where("id = ? AND tenant_id = ?", id, tenantID).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get payment: %w", err)
	}
	list := []Payment{p}
	if err := s.loadAllocations(ctx, schema, tenantID, list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

// List returns the actor's visible payments, newest first, with allocations.
func (s *Service) List(ctx context.Context, schema, tenantID, userID string, f Filter) ([]Payment, error) {
	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	q = q.Where("tenant_id = ?", tenantID)
	if f.PaymentType != "" {
		q = q.Where("payment_type = ?", f.PaymentType)
	}
	if f.ContactID != "" {
		q = q.Where("contact_id = ?", f.ContactID)
	}
	if f.InvoiceID != "" {
		allocs, err := s.table(ctx, schema, "payment_allocations")
		if err != nil {
			return nil, err
		}
		q = q.Where("id IN (?)", allocs.Select("payment_id").Where("tenant_id = ? AND invoice_id = ?", tenantID, f.InvoiceID))
	}
	if f.FromDate != nil {
		q = q.Where("payment_date >= ?", *f.FromDate)
	}
	if f.ToDate != nil {
		q = q.Where("payment_date <= ?", *f.ToDate)
	}
	out := []Payment{}
	if err := q.Order("payment_date DESC, payment_number DESC").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("list payments: %w", err)
	}
	return out, s.loadAllocations(ctx, schema, tenantID, out)
}

// Unallocated returns open payments of a type that still have money to allocate, oldest first.
func (s *Service) Unallocated(ctx context.Context, schema, tenantID, userID string, t PaymentType) ([]Payment, error) {
	if !t.valid() {
		return nil, invalid("type must be RECEIVED or MADE")
	}
	all, err := s.List(ctx, schema, tenantID, userID, Filter{PaymentType: t})
	if err != nil {
		return nil, err
	}
	out := []Payment{}
	for i := len(all) - 1; i >= 0; i-- {
		p := all[i]
		if p.ReversalOfPaymentID == nil && p.ReversedByPaymentID == nil && p.Unallocated().IsPositive() {
			out = append(out, p)
		}
	}
	return out, nil
}

// visible is the payments table restricted to payments with no allocation to an invoice on a
// matter the actor cannot see. Reversals mirror their original's allocations, so they follow it.
func (s *Service) visible(ctx context.Context, schema, tenantID, userID string) (*gorm.DB, error) {
	if userID == "" {
		return nil, errors.New("payment access requires an actor")
	}
	matters, err := contacts.NewGORMRepository(s.db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	q, err := s.table(ctx, schema, "payments")
	if err != nil {
		return nil, err
	}
	allocs, _ := database.QualifiedTable(schema, "payment_allocations")
	invoices, _ := database.QualifiedTable(schema, "invoices")
	return q.Where("NOT EXISTS (SELECT 1 FROM "+allocs+" pa JOIN "+invoices+" i ON i.id = pa.invoice_id AND i.tenant_id = pa.tenant_id"+
		" WHERE pa.payment_id = payments.id AND pa.tenant_id = payments.tenant_id AND i.matter_id IS NOT NULL AND i.matter_id NOT IN (?))", matters), nil
}

func (s *Service) loadAllocations(ctx context.Context, schema, tenantID string, list []Payment) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	byID := make(map[string]*Payment, len(list))
	for i := range list {
		ids[i] = list[i].ID
		list[i].Allocations = []Allocation{}
		byID[list[i].ID] = &list[i]
	}
	table, err := s.table(ctx, schema, "payment_allocations")
	if err != nil {
		return err
	}
	var allocs []Allocation
	if err := table.Where("tenant_id = ? AND payment_id IN ?", tenantID, ids).Order("created_at, id").Find(&allocs).Error; err != nil {
		return fmt.Errorf("get payment allocations: %w", err)
	}
	for _, a := range allocs {
		p := byID[a.PaymentID]
		p.Allocations = append(p.Allocations, a)
	}
	return nil
}

func (s *Service) update(ctx context.Context, schema, tenantID, id string, values map[string]any) error {
	q, err := s.table(ctx, schema, "payments")
	if err != nil {
		return err
	}
	if err := q.Where("id = ? AND tenant_id = ?", id, tenantID).Updates(values).Error; err != nil {
		return fmt.Errorf("update payment: %w", err)
	}
	return nil
}

// nextNumber continues the highest PMT- (received) or OUT- (made) number, 5 digits.
func (s *Service) nextNumber(ctx context.Context, schema, tenantID string, t PaymentType) (string, error) {
	prefix := "PMT-"
	if t == PaymentTypeMade {
		prefix = "OUT-"
	}
	payments, err := s.table(ctx, schema, "payments")
	if err != nil {
		return "", err
	}
	var next int64
	if err := payments.Select("COALESCE(MAX(substring(payment_number FROM ?)::numeric), 0) + 1", "^"+prefix+"([0-9]+)$").
		Where("tenant_id = ?", tenantID).Scan(&next).Error; err != nil {
		return "", fmt.Errorf("generate payment number: %w", err)
	}
	return fmt.Sprintf("%s%05d", prefix, next), nil
}

func (s *Service) table(ctx context.Context, schema, name string) (*gorm.DB, error) {
	return database.TenantTable(s.db.WithContext(ctx), schema, name)
}

// calendarDay keeps the date as given and drops the time, so a date means the same day everywhere.
func calendarDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// BackfillMissing only posts unreversed payments whose allocations the actor can access.
func (s *Service) BackfillMissing(ctx context.Context, schema, tenantID, userID string, closedThrough *time.Time, apply bool) (accounting.BackfillResult, error) {
	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return accounting.BackfillResult{}, err
	}
	q = q.Where("reversed_by_payment_id IS NULL AND reversal_of_payment_id IS NULL AND amount > 0")
	return accounting.BackfillMissing(ctx, s.db, q, schema, tenantID, accounting.SourceTypePayment, "payment_date", closedThrough, apply, func(id string) error {
		p, err := s.lock(ctx, schema, tenantID, userID, id)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(p.Allocations))
		for _, a := range p.Allocations {
			ids = append(ids, a.InvoiceID)
		}
		if _, err = s.invoices.LockAll(ctx, schema, tenantID, userID, ids...); err != nil {
			return err
		}
		entry, bank, err := s.post(ctx, schema, p, p.BankAccount, userID)
		if err != nil {
			return err
		}
		return s.update(ctx, schema, tenantID, id, map[string]any{"journal_entry_id": entry, "bank_account": bank})
	})
}
