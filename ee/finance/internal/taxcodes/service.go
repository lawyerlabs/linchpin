package taxcodes

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Service manages tax codes and the defaults attached to accounts and contacts.
type Service struct {
	repo Repository
}

// NewServiceWithGORM creates a tax code service on a GORM handle, usually the host's ledger transaction.
func NewServiceWithGORM(db *gorm.DB) *Service { return NewServiceWithRepository(NewGORMRepository(db)) }

// NewServiceWithRepository creates a tax code service on a custom repository.
func NewServiceWithRepository(repo Repository) *Service { return &Service{repo: repo} }

// List returns the tenant's tax codes, active first.
func (s *Service) List(ctx context.Context, schemaName, tenantID string, includeInactive bool) ([]TaxCode, error) {
	return s.repo.List(ctx, schemaName, tenantID, includeInactive)
}

// Get returns one tax code by ID.
func (s *Service) Get(ctx context.Context, schemaName, tenantID, id string) (*TaxCode, error) {
	return s.repo.Find(ctx, schemaName, tenantID, "id", id)
}

// GetByCode returns one tax code by its code (case-insensitive).
func (s *Service) GetByCode(ctx context.Context, schemaName, tenantID, code string) (*TaxCode, error) {
	return s.repo.Find(ctx, schemaName, tenantID, "code", code)
}

// Create adds a tenant-defined tax code.
func (s *Service) Create(ctx context.Context, schemaName, tenantID string, req *CreateRequest) (*TaxCode, error) {
	code := &TaxCode{
		ID: uuid.New().String(), TenantID: tenantID, Code: req.Code, Name: req.Name, Kind: req.Kind, Rate: req.Rate,
		AppliesTo: req.AppliesTo, ITCPercent: hundred, IsActive: true, CreatedAt: time.Now(),
	}
	if code.AppliesTo == "" {
		code.AppliesTo = AppliesToBoth
	}
	if req.ITCPercent != nil {
		code.ITCPercent = *req.ITCPercent
	}
	if err := code.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if _, err := s.GetByCode(ctx, schemaName, tenantID, code.Code); err == nil {
		return nil, fmt.Errorf("%w: tax code %q already exists", ErrInvalid, code.Code)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if err := s.repo.Create(ctx, schemaName, code); err != nil {
		return nil, err
	}
	return code, nil
}

// Update changes the editable fields of a tax code. Code and kind never change.
func (s *Service) Update(ctx context.Context, schemaName, tenantID, id string, req *UpdateRequest) (*TaxCode, error) {
	code, err := s.Get(ctx, schemaName, tenantID, id)
	if err != nil {
		return nil, err
	}
	if req.Name != nil {
		code.Name = *req.Name
	}
	var closed *RatePeriod
	if req.Rate != nil && !req.Rate.Equal(code.Rate) {
		closed, err = closePeriod(code, req.RateEffectiveFrom)
		if err != nil {
			return nil, err
		}
		code.RateHistory = append(code.RateHistory, *closed)
		code.Rate = *req.Rate
	}
	if req.AppliesTo != nil {
		code.AppliesTo = *req.AppliesTo
	}
	if req.ITCPercent != nil {
		code.ITCPercent = *req.ITCPercent
	}
	if req.IsActive != nil {
		code.IsActive = *req.IsActive
	}
	if err := code.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if err := s.repo.Update(ctx, schemaName, code, closed); err != nil {
		return nil, err
	}
	// Re-read: a save without a rate change keeps whatever rate is stored now, not the one read above.
	return s.Get(ctx, schemaName, tenantID, id)
}

// closePeriod ends the current rate the day before effectiveFrom. A change must start after
// every earlier change, so rate history only grows forward.
func closePeriod(code *TaxCode, effectiveFrom *string) (*RatePeriod, error) {
	if effectiveFrom == nil || *effectiveFrom == "" {
		return nil, fmt.Errorf("%w: rate_effective_from is required when the rate changes", ErrInvalid)
	}
	start, err := time.Parse("2006-01-02", *effectiveFrom)
	if err != nil {
		return nil, fmt.Errorf("%w: rate_effective_from must be YYYY-MM-DD", ErrInvalid)
	}
	var from *time.Time
	if n := len(code.RateHistory); n > 0 {
		last := dateOnly(code.RateHistory[n-1].ValidTo)
		if !start.After(last.AddDate(0, 0, 1)) {
			return nil, fmt.Errorf("%w: rate_effective_from must be after %s, when the current rate started", ErrInvalid, last.AddDate(0, 0, 1).Format("2006-01-02"))
		}
		next := last.AddDate(0, 0, 1)
		from = &next
	}
	return &RatePeriod{Rate: code.Rate, ValidFrom: from, ValidTo: start.AddDate(0, 0, -1)}, nil
}

// SetAccountDefault sets or clears the default tax code of a GL account.
func (s *Service) SetAccountDefault(ctx context.Context, schemaName, tenantID, accountID string, taxCodeID *string) error {
	return s.setDefault(ctx, schemaName, tenantID, "accounts", accountID, taxCodeID)
}

// SetContactDefault sets or clears the default tax code of a contact.
func (s *Service) SetContactDefault(ctx context.Context, schemaName, tenantID, contactID string, taxCodeID *string) error {
	return s.setDefault(ctx, schemaName, tenantID, "contacts", contactID, taxCodeID)
}

func (s *Service) setDefault(ctx context.Context, schemaName, tenantID, ownerTable, ownerID string, taxCodeID *string) error {
	if taxCodeID != nil {
		code, err := s.Get(ctx, schemaName, tenantID, *taxCodeID)
		if err != nil {
			return err
		}
		if !code.IsActive {
			return fmt.Errorf("%w: %w", ErrInvalid, ErrInactive)
		}
	}
	found, err := s.repo.SetDefault(ctx, schemaName, tenantID, ownerTable, ownerID, taxCodeID)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: %s %s not found", ErrInvalid, ownerTable, ownerID)
	}
	return nil
}

// AccountDefault returns the default tax code of an account, or nil if none is set.
func (s *Service) AccountDefault(ctx context.Context, schemaName, tenantID, accountID string) (*TaxCode, error) {
	return s.defaultFor(ctx, schemaName, tenantID, "accounts", accountID)
}

// ContactDefault returns the default tax code of a contact, or nil if none is set.
func (s *Service) ContactDefault(ctx context.Context, schemaName, tenantID, contactID string) (*TaxCode, error) {
	return s.defaultFor(ctx, schemaName, tenantID, "contacts", contactID)
}

func (s *Service) defaultFor(ctx context.Context, schemaName, tenantID, ownerTable, ownerID string) (*TaxCode, error) {
	id, err := s.repo.DefaultCodeID(ctx, schemaName, tenantID, ownerTable, ownerID)
	if err != nil || id == nil {
		return nil, err
	}
	return s.Get(ctx, schemaName, tenantID, *id)
}

// Defaults returns the default tax code of every account and contact that has one.
func (s *Service) Defaults(ctx context.Context, schemaName, tenantID string) (*Defaults, error) {
	accounts, err := s.repo.ListDefaults(ctx, schemaName, tenantID, "accounts")
	if err != nil {
		return nil, err
	}
	contacts, err := s.repo.ListDefaults(ctx, schemaName, tenantID, "contacts")
	if err != nil {
		return nil, err
	}
	return &Defaults{Accounts: accounts, Contacts: contacts}, nil
}
