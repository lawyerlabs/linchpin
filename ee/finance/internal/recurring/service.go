package recurring

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
)

// Service manages recurring invoice templates within a host ledger transaction.
// Follows the ee/finance pattern: takes tx, builds repository on it, never opens its own transactions.
type Service struct {
	repo *repository
	inv  *invoicing.Service
	tax  taxcodes.LineResolver
}

// NewService builds a Service on the host ledger transaction.
func NewService(tx *gorm.DB, inv *invoicing.Service, tax taxcodes.LineResolver) *Service {
	return &Service{repo: newRepository(tx), inv: inv, tax: tax}
}

// Create saves a new template with its lines.
func (s *Service) Create(ctx context.Context, schema, tenantID, userID string, req *CreateRecurringInvoiceRequest) (*RecurringInvoice, error) {
	attachPDF := true
	if req.AttachPDFToEmail != nil {
		attachPDF = *req.AttachPDFToEmail
	}
	emailTpl := req.EmailTemplateType
	if emailTpl == "" {
		emailTpl = "INVOICE_SEND"
	}
	ri := &RecurringInvoice{
		ID: uuid.NewString(), TenantID: tenantID,
		MatterID: req.matterID, SourceInvoiceID: req.sourceInvoiceID, SourceState: "independent",
		Name:                   req.Name,
		ContactID:              req.ContactID,
		InvoiceType:            req.InvoiceType,
		Currency:               req.Currency,
		ExchangeRate:           req.ExchangeRate,
		Frequency:              req.Frequency,
		StartDate:              req.StartDate,
		EndDate:                req.EndDate,
		NextGenerationDate:     req.StartDate,
		PaymentTermsDays:       req.PaymentTermsDays,
		Reference:              req.Reference,
		Notes:                  req.Notes,
		IsActive:               true,
		CreatedAt:              time.Now(),
		CreatedBy:              userID,
		UpdatedAt:              time.Now(),
		SendEmailOnGeneration:  req.SendEmailOnGeneration,
		EmailTemplateType:      emailTpl,
		RecipientEmailOverride: req.RecipientEmailOverride,
		AttachPDFToEmail:       attachPDF,
		EmailSubjectOverride:   req.EmailSubjectOverride,
		EmailMessage:           req.EmailMessage,
	}
	if req.sourceInvoiceID != nil {
		ri.SourceState = "invoice"
	}
	if ri.ExchangeRate.IsNegative() {
		return nil, fmt.Errorf("%w: exchange rate must be positive", ErrInvalid)
	}
	if ri.ExchangeRate.IsZero() {
		ri.ExchangeRate = decimal.NewFromInt(1)
	}
	if ri.InvoiceType == "" {
		ri.InvoiceType = "SALES"
	}
	if ri.PaymentTermsDays == 0 {
		ri.PaymentTermsDays = 14
	}

	lines, err := s.buildLines(ctx, schema, tenantID, ri, req.Lines)
	if err != nil {
		return nil, err
	}
	ri.Lines = lines

	if err := ri.Validate(); err != nil {
		return nil, err
	}
	if err := s.repo.validateInvoiceContact(ctx, schema, tenantID, ri); err != nil {
		return nil, err
	}

	if err := s.repo.requireWritableMatter(ctx, schema, tenantID, userID, ri.MatterID); err != nil {
		return nil, err
	}
	if ri.MatterID != nil {
		ri.MatterScheduleApprovedBy = &userID
	}
	if err := s.repo.insert(ctx, schema, ri); err != nil {
		return nil, err
	}
	for i := range ri.Lines {
		if err := s.repo.insertLine(ctx, schema, &ri.Lines[i]); err != nil {
			return nil, err
		}
	}
	ri.Lines = nil // create response omits lines; use GET to retrieve them
	return ri, nil
}

// CreateFromInvoice builds a template copying lines from an existing invoice.
func (s *Service) CreateFromInvoice(ctx context.Context, schema, tenantID, userID string, req *CreateFromInvoiceRequest) (*RecurringInvoice, error) {
	inv, err := s.inv.Get(ctx, schema, tenantID, userID, req.InvoiceID)
	if err != nil {
		return nil, fmt.Errorf("get invoice: %w", err)
	}

	if !inv.ExchangeRate.IsPositive() {
		return nil, fmt.Errorf("%w: source invoice exchange rate must be positive", ErrInvalid)
	}

	lineReqs := make([]CreateRecurringInvoiceLineRequest, len(inv.Lines))
	for i, l := range inv.Lines {
		lineReqs[i] = CreateRecurringInvoiceLineRequest{
			Description: l.Description, Quantity: l.Quantity, Unit: l.Unit,
			UnitPrice: l.UnitPrice, DiscountPercent: l.DiscountPercent, TaxRate: l.TaxRate,
			AccountID: l.AccountID, TaxCodeID: l.TaxCodeID, TaxTreatment: l.TaxTreatment,
		}
	}

	createReq := &CreateRecurringInvoiceRequest{
		sourceInvoiceID: &inv.ID, matterID: inv.MatterID,
		Name: req.Name, ContactID: inv.ContactID, InvoiceType: string(inv.InvoiceType),
		Currency: inv.Currency, ExchangeRate: inv.ExchangeRate, Frequency: req.Frequency, StartDate: req.StartDate,
		EndDate: req.EndDate, PaymentTermsDays: req.PaymentTermsDays,
		Reference: inv.Reference, Notes: inv.Notes, Lines: lineReqs, UserID: userID,
	}
	return s.Create(ctx, schema, tenantID, userID, createReq)
}

// Get returns a template with lines, or ErrNotFound when missing or hidden.
func (s *Service) Get(ctx context.Context, schema, tenantID, userID, id string) (*RecurringInvoice, error) {
	ri, err := s.repo.getByID(ctx, schema, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	ri.Lines, err = s.repo.getLines(ctx, schema, id)
	return ri, err
}

// List returns templates visible to userID, ordered by next_generation_date.
func (s *Service) List(ctx context.Context, schema, tenantID, userID string, activeOnly bool) ([]RecurringInvoice, error) {
	return s.repo.list(ctx, schema, tenantID, userID, activeOnly)
}

// Update applies a partial update to a template.
func (s *Service) Update(ctx context.Context, schema, tenantID, userID, id string, req *UpdateRecurringInvoiceRequest) (*RecurringInvoice, error) {
	if _, err := s.repo.lockWritable(ctx, schema, tenantID, userID, id); err != nil {
		return nil, err
	}
	ri, err := s.Get(ctx, schema, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	if ri.MatterScheduleApprovedBy != nil {
		ri.MatterScheduleApprovedBy = &userID
	}
	if req.Name != nil {
		ri.Name = *req.Name
	}
	if req.ContactID != nil {
		ri.ContactID = *req.ContactID
	}
	if req.Frequency != nil {
		ri.Frequency = *req.Frequency
	}
	if req.EndDate != nil {
		ri.EndDate = req.EndDate
	}
	if req.PaymentTermsDays != nil {
		ri.PaymentTermsDays = *req.PaymentTermsDays
	}
	if req.Reference != nil {
		ri.Reference = *req.Reference
	}
	if req.Notes != nil {
		ri.Notes = *req.Notes
	}
	if req.SendEmailOnGeneration != nil {
		ri.SendEmailOnGeneration = *req.SendEmailOnGeneration
	}
	if req.EmailTemplateType != nil {
		ri.EmailTemplateType = *req.EmailTemplateType
	}
	if req.RecipientEmailOverride != nil {
		ri.RecipientEmailOverride = *req.RecipientEmailOverride
	}
	if req.AttachPDFToEmail != nil {
		ri.AttachPDFToEmail = *req.AttachPDFToEmail
	}
	if req.EmailSubjectOverride != nil {
		ri.EmailSubjectOverride = *req.EmailSubjectOverride
	}
	if req.EmailMessage != nil {
		ri.EmailMessage = *req.EmailMessage
	}
	if req.ExchangeRate != nil {
		if !req.ExchangeRate.IsPositive() {
			return nil, fmt.Errorf("%w: exchange rate must be positive", ErrInvalid)
		}
		ri.ExchangeRate = *req.ExchangeRate
	}
	ri.UpdatedAt = time.Now()

	var newLines []RecurringInvoiceLine
	if len(req.Lines) > 0 {
		if ri.PricingReviewRequired {
			if req.ExchangeRate == nil {
				return nil, fmt.Errorf("%w: confirm the exchange rate and each line tax treatment", ErrInvalid)
			}
			for _, line := range req.Lines {
				if line.TaxTreatment == "" {
					return nil, fmt.Errorf("%w: confirm the tax treatment on every replacement line", ErrInvalid)
				}
			}
			ri.PricingReviewRequired = false
		}
		if newLines, err = s.buildLines(ctx, schema, tenantID, ri, req.Lines); err != nil {
			return nil, err
		}
	}

	if len(newLines) > 0 {
		ri.Lines = newLines
	}
	if err := ri.Validate(); err != nil {
		return nil, err
	}
	if err := s.repo.validateInvoiceContact(ctx, schema, tenantID, ri); err != nil {
		return nil, err
	}
	if err := s.repo.update(ctx, schema, ri); err != nil {
		return nil, err
	}
	if len(newLines) > 0 {
		if err := s.repo.deleteLines(ctx, schema, id); err != nil {
			return nil, err
		}
		for i := range newLines {
			if err := s.repo.insertLine(ctx, schema, &newLines[i]); err != nil {
				return nil, err
			}
		}
		ri.Lines = newLines
	}
	return ri, nil
}

// Delete removes a template.
func (s *Service) Delete(ctx context.Context, schema, tenantID, userID, id string) error {
	if _, err := s.repo.lockWritable(ctx, schema, tenantID, userID, id); err != nil {
		return err
	}
	return s.repo.delete(ctx, schema, tenantID, id)
}

// Pause deactivates a template.
func (s *Service) Pause(ctx context.Context, schema, tenantID, userID, id string) error {
	return s.repo.setActive(ctx, schema, tenantID, userID, id, false)
}

// Resume reactivates a template.
func (s *Service) Resume(ctx context.Context, schema, tenantID, userID, id string) error {
	return s.repo.setActive(ctx, schema, tenantID, userID, id, true)
}

// Generate creates one invoice from the template whether or not it is due.
func (s *Service) Generate(ctx context.Context, schema, tenantID, userID, id string) (*GenerationResult, error) {
	return s.generate(ctx, schema, tenantID, userID, id, nil, false)
}

// GenerateDue generates invoices for all due templates of one tenant in one go.
// This is an explicit operator action. Scheduled runs have their own daily limit.
func (s *Service) GenerateDue(ctx context.Context, schema, tenantID, userID string, asOf time.Time) ([]GenerationResult, error) {
	ids, err := s.repo.dueIDs(ctx, schema, tenantID, userID, asOf, false)
	if err != nil {
		return nil, fmt.Errorf("list due recurring invoices: %w", err)
	}

	results := make([]GenerationResult, 0, len(ids))
	for _, id := range ids {
		var result *GenerationResult
		itemErr, txErr := s.repo.withItemSavepoint(ctx, func() error {
			var err error
			result, err = s.generate(ctx, schema, tenantID, userID, id, &asOf, false)
			return err
		})
		if txErr != nil {
			return nil, txErr
		}
		if skippedGeneration(itemErr) {
			continue
		}
		if itemErr != nil {
			if !invalidGeneration(itemErr) {
				return nil, errors.New("recurring invoice generation failed")
			}
			results = append(results, GenerationResult{RecurringInvoiceID: id, Status: GenerationStatusError, Error: "Review the recurring invoice template before generating again"})
			continue
		}
		results = append(results, *result)
	}
	return results, nil
}

// GenerateScheduled creates at most one draft per approved template and firm
// calendar date. The host rolls back the firm run on any unexpected failure.
func (s *Service) GenerateScheduled(ctx context.Context, schema, tenantID, actorID string, today time.Time) (bool, error) {
	if actorID == "" {
		return false, errors.New("scheduled generation requires an actor")
	}
	ids, err := s.repo.dueIDs(ctx, schema, tenantID, actorID, today, true)
	if err != nil {
		return false, err
	}
	generated := false
	for _, id := range ids {
		itemErr, txErr := s.repo.withItemSavepoint(ctx, func() error {
			_, err := s.generate(ctx, schema, tenantID, actorID, id, &today, true)
			return err
		})
		if txErr != nil {
			return false, txErr
		}
		if itemErr == nil {
			generated = true
		} else if !skippedGeneration(itemErr) && !invalidGeneration(itemErr) {
			return false, itemErr
		}
	}
	return generated, nil
}

func skippedGeneration(err error) bool {
	return errors.Is(err, errNotDue) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrInactive) ||
		errors.Is(err, invoicing.ErrNotFound) || errors.Is(err, invoicing.ErrScheduledMatterMissing)
}

func invalidGeneration(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, invoicing.ErrInvalid) || errors.Is(err, taxcodes.ErrInvalid) ||
		errors.Is(err, taxcodes.ErrNotFound) || errors.As(err, &pgErr) && pgErr.Code == "22003"
}

// errNotDue means the template was updated between listing and locking.
var errNotDue = errors.New("recurring invoice is no longer due")

// generate creates one invoice and advances the schedule atomically under the row lock.
func (s *Service) generate(ctx context.Context, schema, tenantID, userID, id string, dueBy *time.Time, scheduled bool) (*GenerationResult, error) {
	// Lock the template, check due date, create invoice, advance schedule — all in the same tx.
	ri, err := s.repo.lockByID(ctx, schema, tenantID, userID, id, scheduled)
	if err != nil {
		return nil, err
	}
	if scheduled && (!ri.IsDue(*dueBy) || ri.LastScheduledDate != nil && !ri.LastScheduledDate.Before(*dueBy)) {
		return nil, errNotDue
	}
	if !ri.IsActive {
		return nil, ErrInactive
	}
	if dueBy != nil && !ri.IsDue(*dueBy) {
		return nil, errNotDue
	}

	ri.Lines, err = s.repo.getLines(ctx, schema, id)
	if err != nil {
		return nil, fmt.Errorf("get recurring invoice lines: %w", err)
	}

	now := time.Now()
	lineReqs := make([]invoicing.CreateInvoiceLineRequest, len(ri.Lines))
	for i, l := range ri.Lines {
		lineReqs[i] = invoicing.CreateInvoiceLineRequest{
			Description: l.Description, Quantity: l.Quantity, Unit: l.Unit,
			UnitPrice: l.UnitPrice, DiscountPercent: l.DiscountPercent, TaxRate: l.TaxRate,
			AccountID: l.AccountID, TaxCodeID: l.TaxCodeID, TaxTreatment: l.TaxTreatment,
		}
	}

	req := &invoicing.CreateInvoiceRequest{
		InvoiceType:  invoicing.InvoiceType(ri.InvoiceType),
		MatterID:     ri.MatterID,
		ContactID:    ri.ContactID,
		IssueDate:    now,
		DueDate:      now.AddDate(0, 0, ri.PaymentTermsDays),
		Currency:     ri.Currency,
		ExchangeRate: ri.ExchangeRate,
		Reference:    ri.Reference,
		Notes:        ri.Notes,
		Lines:        lineReqs,
	}
	create := s.inv.Create
	var scheduledDay *time.Time
	if scheduled {
		scheduledDay = dueBy
		req.IssueDate, req.DueDate = *dueBy, dueBy.AddDate(0, 0, ri.PaymentTermsDays)
		create = s.inv.CreateScheduledDraft
	}
	inv, err := create(ctx, schema, tenantID, userID, req)
	if err != nil {
		return nil, fmt.Errorf("create invoice: %w", err)
	}

	// Advance one period, as legacy does: an overdue template catches up one missed invoice per run
	// instead of silently skipping periods.
	nextDate := ri.CalculateNextDate(ri.NextGenerationDate)
	if err := s.repo.advanceAfterGeneration(ctx, schema, tenantID, id, nextDate, now, scheduledDay); err != nil {
		return nil, fmt.Errorf("advance schedule: %w", err)
	}
	if err := s.repo.linkInvoice(ctx, schema, inv.ID, id); err != nil {
		return nil, fmt.Errorf("link generated invoice: %w", err)
	}

	return &GenerationResult{
		RecurringInvoiceID:     id,
		GeneratedInvoiceID:     inv.ID,
		GeneratedInvoiceNumber: inv.InvoiceNumber,
		Status:                 GenerationStatusGenerated,
		EmailSent:              false,
		EmailStatus:            "SKIPPED", // email sending skipped in this release
	}, nil
}

// ListHeld returns held templates the actor can review.
func (s *Service) ListHeld(ctx context.Context, schema, tenantID, actorID string) ([]HeldTemplate, error) {
	return s.repo.listHeld(ctx, schema, tenantID, actorID)
}

// VerifySource promotes a held template to independent (or links it to an invoice).
func (s *Service) VerifySource(ctx context.Context, schema, tenantID, id, actorID string, invoiceID *string) error {
	return s.repo.verifySource(ctx, schema, tenantID, id, actorID, invoiceID)
}

// buildLines resolves tax codes for the given line requests.
// Line failures are *LineError with a 1-based line number. Database errors are returned unwrapped.
func (s *Service) buildLines(ctx context.Context, schema, tenantID string, ri *RecurringInvoice, reqs []CreateRecurringInvoiceLineRequest) ([]RecurringInvoiceLine, error) {
	lines := make([]RecurringInvoiceLine, 0, len(reqs))
	accounts := accounting.NewGORMRepository(s.repo.db)
	for i, req := range reqs {
		lineErr := func(err error) error { return &LineError{Line: i + 1, Err: err} }
		if req.AccountID != nil && *req.AccountID != "" {
			if _, err := uuid.Parse(*req.AccountID); err != nil {
				return nil, lineErr(fmt.Errorf("%w: account_id must be a valid UUID", ErrInvalid))
			}
			if err := accounts.LockActiveAccounts(ctx, schema, tenantID, []string{*req.AccountID}); err != nil {
				if errors.Is(err, accounting.ErrInvalidInput) {
					return nil, lineErr(err)
				}
				return nil, err
			}
		}
		treatment, err := invoicing.NormalizeTaxTreatment(string(req.TaxTreatment))
		if err != nil {
			return nil, lineErr(fmt.Errorf("%w: invalid tax treatment", ErrInvalid))
		}
		line := RecurringInvoiceLine{
			ID: uuid.NewString(), RecurringInvoiceID: ri.ID, LineNumber: i + 1,
			Description: req.Description, Quantity: req.Quantity, Unit: req.Unit,
			UnitPrice: req.UnitPrice, DiscountPercent: req.DiscountPercent,
			TaxRate: req.TaxRate, TaxTreatment: treatment, AccountID: req.AccountID,
		}
		if line.Quantity.IsZero() {
			line.Quantity = decimal.NewFromInt(1)
		}
		if s.tax != nil {
			q := taxcodes.Requested(req.TaxCodeID, req.TaxCode, req.TaxRate)
			// Skip resolver when no code requested and rate is explicitly zero.
			if q.CodeID != "" || q.Code != "" || q.Rate != nil {
				q.ContactID = ri.ContactID
				q.Date = ri.NextGenerationDate
				if q.Date.IsZero() {
					q.Date = ri.StartDate
				}
				q.Purchase = invoicing.InvoiceType(ri.InvoiceType).IsPayablesSide()
				if req.AccountID != nil {
					q.AccountID = *req.AccountID
				}
				tax, err := s.tax.ResolveLine(ctx, schema, tenantID, q)
				if err != nil {
					return nil, lineErr(err)
				}
				line.TaxRate, line.TaxCodeID = tax.Rate, &tax.Code.ID
			}
		}
		if line.TaxTreatment == invoicing.TaxTreatmentReverseCharge && !line.TaxRate.IsPositive() {
			return nil, lineErr(fmt.Errorf("%w: reverse charge requires a positive tax rate", ErrInvalid))
		}
		lines = append(lines, line)
	}
	return lines, nil
}
