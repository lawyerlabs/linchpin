package assets

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// Service runs fixed-asset operations inside one host ledger transaction.
// It never opens its own transactions; callers supply the transaction in tx.
type Service struct {
	db     *gorm.DB
	ledger *accounting.Service
}

// NewService binds the service to transaction tx and the accounting service built on it.
func NewService(tx *gorm.DB, ledger *accounting.Service) *Service {
	return &Service{db: tx, ledger: ledger}
}

// --- category helpers ---

func (s *Service) set(schema string) (*gorm.DB, error) {
	return database.TenantTable(s.db, schema, "asset_categories")
}

func (s *Service) assets(schema string) (*gorm.DB, error) {
	return database.TenantTable(s.db, schema, "fixed_assets")
}

func (s *Service) depEntries(schema string) (*gorm.DB, error) {
	return database.TenantTable(s.db, schema, "depreciation_entries")
}

// ListCategories returns all categories for a tenant.
func (s *Service) ListCategories(ctx context.Context, schema, tenantID string) ([]AssetCategory, error) {
	categoriesTable, err := s.set(schema)
	if err != nil {
		return nil, err
	}

	var cats []AssetCategory
	if err := categoriesTable.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("name").Find(&cats).Error; err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	return cats, nil
}

// CreateCategory creates a new asset category.
func (s *Service) CreateCategory(ctx context.Context, schema, tenantID string, req *CreateCategoryRequest) (*AssetCategory, error) {
	categoriesTable, err := s.set(schema)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalid)
	}
	cat := &AssetCategory{
		ID:                            uuid.New().String(),
		TenantID:                      tenantID,
		Name:                          req.Name,
		Description:                   req.Description,
		DepreciationMethod:            req.DepreciationMethod,
		DefaultUsefulLifeMonths:       req.DefaultUsefulLifeMonths,
		DefaultResidualValuePercent:   req.DefaultResidualValuePercent,
		AssetAccountID:                req.AssetAccountID,
		DepreciationExpenseAccountID:  req.DepreciationExpenseAccountID,
		AccumulatedDepreciationAcctID: req.AccumulatedDepreciationAcctID,
		CreatedAt:                     time.Now(),
		UpdatedAt:                     time.Now(),
	}
	if cat.DepreciationMethod == "" {
		cat.DepreciationMethod = DepreciationStraightLine
	}
	if cat.DefaultUsefulLifeMonths <= 0 {
		cat.DefaultUsefulLifeMonths = 60
	}
	if err := categoriesTable.WithContext(ctx).Create(cat).Error; err != nil {
		return nil, fmt.Errorf("create category: %w", err)
	}
	return cat, nil
}

// GetCategory returns a category by ID, scoped to the tenant.
func (s *Service) GetCategory(ctx context.Context, schema, tenantID, id string) (*AssetCategory, error) {
	categoriesTable, err := s.set(schema)
	if err != nil {
		return nil, err
	}

	var cat AssetCategory
	err = categoriesTable.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).First(&cat).Error
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	return &cat, nil
}

// DeleteCategory deletes a category.
func (s *Service) DeleteCategory(ctx context.Context, schema, tenantID, id string) error {
	categoriesTable, err := s.set(schema)
	if err != nil {
		return err
	}

	assetsTable, err := s.assets(schema)
	if err != nil {
		return err
	}
	var existing int64
	if err := assetsTable.WithContext(ctx).Where("category_id = ? AND tenant_id = ?", id, tenantID).Count(&existing).Error; err != nil {
		return fmt.Errorf("check category assets: %w", err)
	}
	if existing > 0 {
		return fmt.Errorf("%w: category is used by assets", ErrStateConflict)
	}
	res := categoriesTable.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&AssetCategory{})
	if res.Error != nil {
		return fmt.Errorf("delete category: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// --- asset CRUD ---

// ListAssets returns assets with optional filtering.
func (s *Service) ListAssets(ctx context.Context, schema, tenantID string, f AssetFilter) ([]FixedAsset, error) {
	assetsTable, err := s.assets(schema)
	if err != nil {
		return nil, err
	}

	q := assetsTable.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.CategoryID != "" {
		q = q.Where("category_id = ?", f.CategoryID)
	}
	if f.Search != "" {
		like := "%" + f.Search + "%"
		q = q.Where("name ILIKE ? OR asset_number ILIKE ?", like, like)
	}
	var assets []FixedAsset
	if err := q.Order("asset_number").Find(&assets).Error; err != nil {
		return nil, fmt.Errorf("list assets: %w", err)
	}
	return assets, nil
}

// CreateAsset creates a new fixed asset in DRAFT status.
func (s *Service) CreateAsset(ctx context.Context, schema, tenantID string, req *CreateAssetRequest) (*FixedAsset, error) {
	assetsTable, err := s.assets(schema)
	if err != nil {
		return nil, err
	}

	var category *AssetCategory
	if req.CategoryID != nil && strings.TrimSpace(*req.CategoryID) != "" {
		cat, err := s.GetCategory(ctx, schema, tenantID, *req.CategoryID)
		if err != nil {
			return nil, fmt.Errorf("get category: %w", err)
		}
		category = cat
	}
	if req.SupplierID != nil && strings.TrimSpace(*req.SupplierID) != "" {
		if _, err := contacts.NewGORMRepository(s.db).GetByID(ctx, schema, tenantID, strings.TrimSpace(*req.SupplierID)); err != nil {
			return nil, fmt.Errorf("get supplier: %w", err)
		}
	}

	asset := &FixedAsset{
		ID:                            uuid.New().String(),
		TenantID:                      tenantID,
		Name:                          req.Name,
		Description:                   req.Description,
		CategoryID:                    req.CategoryID,
		Status:                        AssetStatusDraft,
		PurchaseDate:                  req.PurchaseDate,
		PurchaseCost:                  req.PurchaseCost,
		SupplierID:                    req.SupplierID,
		SerialNumber:                  req.SerialNumber,
		Location:                      req.Location,
		DepreciationMethod:            req.DepreciationMethod,
		UsefulLifeMonths:              req.UsefulLifeMonths,
		ResidualValue:                 req.ResidualValue,
		DepreciationStartDate:         req.DepreciationStartDate,
		AccumulatedDepreciation:       decimal.Zero,
		AssetAccountID:                req.AssetAccountID,
		DepreciationExpenseAccountID:  req.DepreciationExpenseAccountID,
		AccumulatedDepreciationAcctID: req.AccumulatedDepreciationAcctID,
		CreatedAt:                     time.Now(),
		CreatedBy:                     req.UserID,
		UpdatedAt:                     time.Now(),
	}

	applyDefaultsFromCategory(asset, category)
	asset.BookValue = asset.PurchaseCost

	if err := asset.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}

	// Use the largest existing suffix so deleting a draft cannot cause a collision.
	var lastNumber int64
	if err := s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", tenantID+":asset-number").Error; err != nil {
		return nil, fmt.Errorf("lock asset number: %w", err)
	}
	if err := assetsTable.WithContext(ctx).
		Where("tenant_id = ? AND asset_number ~ '^FA-[0-9]+$'", tenantID).
		Select("COALESCE(MAX(CAST(substring(asset_number from 4) AS bigint)), 0)").
		Scan(&lastNumber).Error; err != nil {
		return nil, fmt.Errorf("generate asset number: %w", err)
	}
	asset.AssetNumber = fmt.Sprintf("FA-%05d", lastNumber+1)

	if err := assetsTable.WithContext(ctx).Create(asset).Error; err != nil {
		return nil, fmt.Errorf("create asset: %w", err)
	}
	return asset, nil
}

// GetAsset returns an asset by ID, scoped to tenant.
func (s *Service) GetAsset(ctx context.Context, schema, tenantID, id string) (*FixedAsset, error) {
	assetsTable, err := s.assets(schema)
	if err != nil {
		return nil, err
	}

	var asset FixedAsset
	err = assetsTable.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).First(&asset).Error
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	return &asset, nil
}

// UpdateAsset updates a DRAFT or ACTIVE asset.
func (s *Service) UpdateAsset(ctx context.Context, schema, tenantID, id string, req *UpdateAssetRequest) (*FixedAsset, error) {
	assetsTable, err := s.assets(schema)
	if err != nil {
		return nil, err
	}

	asset, err := s.GetAsset(ctx, schema, tenantID, id)
	if err != nil {
		return nil, err
	}
	if asset.Status != AssetStatusDraft && asset.Status != AssetStatusActive {
		return nil, fmt.Errorf("%w: only draft or active assets can be updated", ErrStateConflict)
	}

	var category *AssetCategory
	if req.CategoryID != nil && strings.TrimSpace(*req.CategoryID) != "" {
		cat, err := s.GetCategory(ctx, schema, tenantID, *req.CategoryID)
		if err != nil {
			return nil, fmt.Errorf("get category: %w", err)
		}
		category = cat
		asset.CategoryID = req.CategoryID
	}

	if strings.TrimSpace(req.Name) != "" {
		asset.Name = req.Name
	}
	if req.Description != "" {
		asset.Description = req.Description
	}
	if req.SerialNumber != "" {
		asset.SerialNumber = req.SerialNumber
	}
	if req.Location != "" {
		asset.Location = req.Location
	}
	if req.DepreciationMethod != "" {
		asset.DepreciationMethod = req.DepreciationMethod
	} else if category != nil && category.DepreciationMethod != "" {
		asset.DepreciationMethod = category.DepreciationMethod
	}
	if req.UsefulLifeMonths > 0 {
		asset.UsefulLifeMonths = req.UsefulLifeMonths
	} else if category != nil && category.DefaultUsefulLifeMonths > 0 {
		asset.UsefulLifeMonths = category.DefaultUsefulLifeMonths
	}
	if !req.ResidualValue.IsZero() {
		asset.ResidualValue = req.ResidualValue
	} else if category != nil && category.DefaultResidualValuePercent.GreaterThan(decimal.Zero) {
		asset.ResidualValue = asset.PurchaseCost.Mul(category.DefaultResidualValuePercent).Div(decimal.NewFromInt(100)).Round(2)
	}
	if req.AssetAccountID != nil {
		asset.AssetAccountID = ptrIfNotEmpty(*req.AssetAccountID)
	} else if category != nil && category.AssetAccountID != nil {
		asset.AssetAccountID = category.AssetAccountID
	}
	if req.DepreciationExpenseAccountID != nil {
		asset.DepreciationExpenseAccountID = ptrIfNotEmpty(*req.DepreciationExpenseAccountID)
	} else if category != nil && category.DepreciationExpenseAccountID != nil {
		asset.DepreciationExpenseAccountID = category.DepreciationExpenseAccountID
	}
	if req.AccumulatedDepreciationAcctID != nil {
		asset.AccumulatedDepreciationAcctID = ptrIfNotEmpty(*req.AccumulatedDepreciationAcctID)
	} else if category != nil && category.AccumulatedDepreciationAcctID != nil {
		asset.AccumulatedDepreciationAcctID = category.AccumulatedDepreciationAcctID
	}
	if asset.DepreciationMethod == "" {
		asset.DepreciationMethod = DepreciationStraightLine
	}
	asset.UpdatedAt = time.Now()

	if err := asset.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := assetsTable.WithContext(ctx).Save(asset).Error; err != nil {
		return nil, fmt.Errorf("update asset: %w", err)
	}
	return asset, nil
}

// DeleteAsset deletes a DRAFT asset.
func (s *Service) DeleteAsset(ctx context.Context, schema, tenantID, id string) error {
	assetsTable, err := s.assets(schema)
	if err != nil {
		return err
	}

	asset, err := s.GetAsset(ctx, schema, tenantID, id)
	if err != nil {
		return err
	}
	if asset.Status != AssetStatusDraft {
		return fmt.Errorf("%w: only draft assets can be deleted", ErrStateConflict)
	}
	res := assetsTable.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&FixedAsset{})
	if res.Error != nil {
		return fmt.Errorf("delete asset: %w", res.Error)
	}
	return nil
}

// ActivateAsset transitions a DRAFT asset to ACTIVE.
func (s *Service) ActivateAsset(ctx context.Context, schema, tenantID, id string) error {
	assetsTable, err := s.assets(schema)
	if err != nil {
		return err
	}

	asset, err := s.GetAsset(ctx, schema, tenantID, id)
	if err != nil {
		return err
	}
	if asset.Status != AssetStatusDraft {
		return fmt.Errorf("%w: only draft assets can be activated", ErrStateConflict)
	}
	return assetsTable.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		Updates(map[string]any{"status": AssetStatusActive, "updated_at": time.Now()}).Error
}

// DisposeAsset posts a disposal journal entry and marks the asset disposed/sold.
func (s *Service) DisposeAsset(ctx context.Context, schema, tenantID, id string, req *DisposeAssetRequest) error {
	assetsTable, err := s.assets(schema)
	if err != nil {
		return err
	}

	asset, err := s.GetAsset(ctx, schema, tenantID, id)
	if err != nil {
		return err
	}
	if asset.Status != AssetStatusActive {
		return fmt.Errorf("%w: only active assets can be disposed", ErrStateConflict)
	}
	if req.DisposalDate.IsZero() {
		return fmt.Errorf("%w: disposal date is required", ErrInvalid)
	}
	if !isValidDisposalMethod(req.DisposalMethod) {
		return fmt.Errorf("%w: invalid disposal method %q", ErrInvalid, req.DisposalMethod)
	}
	if req.DisposalProceeds.LessThan(decimal.Zero) {
		return fmt.Errorf("%w: disposal proceeds cannot be negative", ErrInvalid)
	}

	jeID, err := s.recordDisposalJournal(ctx, schema, tenantID, asset, req)
	if err != nil {
		return err
	}

	newStatus := AssetStatusDisposed
	if req.DisposalMethod == DisposalSold {
		newStatus = AssetStatusSold
	}

	updates := map[string]any{
		"status":                    newStatus,
		"disposal_date":             req.DisposalDate,
		"disposal_method":           req.DisposalMethod,
		"disposal_proceeds":         req.DisposalProceeds,
		"disposal_notes":            req.DisposalNotes,
		"disposal_journal_entry_id": jeID,
		"updated_at":                time.Now(),
	}
	return assetsTable.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		Updates(updates).Error
}

// RecordDepreciation records one period of depreciation for an ACTIVE asset.
// It locks the asset row FOR UPDATE and returns ErrStateConflict (409) if:
//   - asset is not ACTIVE
//   - asset is fully depreciated
//   - this period was already recorded (unique constraint on asset_id+period_start+period_end)
func (s *Service) RecordDepreciation(ctx context.Context, schema, tenantID, assetID string, req *RecordDepreciationRequest) (*DepreciationEntry, error) {
	assetsTable, err := s.assets(schema)
	if err != nil {
		return nil, err
	}

	entriesTable, err := s.depEntries(schema)
	if err != nil {
		return nil, err
	}

	// Lock the asset row to prevent duplicate same-period recordings.
	var asset FixedAsset
	err = assetsTable.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND tenant_id = ?", assetID, tenantID).
		First(&asset).Error
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}

	if asset.Status != AssetStatusActive {
		return nil, fmt.Errorf("%w: only active assets can be depreciated", ErrStateConflict)
	}

	// Check for duplicate period before computing anything.
	var existing int64
	if err := entriesTable.WithContext(ctx).
		Where("asset_id = ? AND period_start = ? AND period_end = ?", assetID, req.PeriodStart, req.PeriodEnd).
		Count(&existing).Error; err != nil {
		return nil, fmt.Errorf("check depreciation period: %w", err)
	}
	if existing > 0 {
		return nil, fmt.Errorf("%w: depreciation for this period is already recorded", ErrStateConflict)
	}

	depAmount := asset.CalculateMonthlyDepreciation()
	if depAmount.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("%w: no depreciation to record (asset may be fully depreciated)", ErrStateConflict)
	}
	// Cap at the remaining depreciable amount.
	maxDep := asset.PurchaseCost.Sub(asset.ResidualValue).Sub(asset.AccumulatedDepreciation)
	if depAmount.GreaterThan(maxDep) {
		depAmount = maxDep
	}
	if depAmount.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("%w: asset is fully depreciated", ErrStateConflict)
	}

	newAccum := asset.AccumulatedDepreciation.Add(depAmount)
	newBook := asset.PurchaseCost.Sub(newAccum)

	entry := &DepreciationEntry{
		ID:                 uuid.New().String(),
		TenantID:           tenantID,
		AssetID:            assetID,
		DepreciationDate:   time.Now(),
		PeriodStart:        req.PeriodStart,
		PeriodEnd:          req.PeriodEnd,
		DepreciationAmount: depAmount,
		AccumulatedTotal:   newAccum,
		BookValueAfter:     newBook,
		CreatedAt:          time.Now(),
		CreatedBy:          req.UserID,
	}

	jeID, err := s.recordDepreciationJournal(ctx, schema, tenantID, &asset, entry)
	if err != nil {
		return nil, err
	}
	entry.JournalEntryID = jeID

	if err := entriesTable.WithContext(ctx).Create(entry).Error; err != nil {
		return nil, fmt.Errorf("create depreciation entry: %w", err)
	}

	now := time.Now()
	if err := assetsTable.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", assetID, tenantID).
		Updates(map[string]any{
			"accumulated_depreciation": newAccum,
			"book_value":               newBook,
			"last_depreciation_date":   now,
			"updated_at":               now,
		}).Error; err != nil {
		return nil, fmt.Errorf("update asset depreciation: %w", err)
	}

	return entry, nil
}

// GetDepreciationHistory returns all depreciation entries for an asset.
func (s *Service) GetDepreciationHistory(ctx context.Context, schema, tenantID, assetID string) ([]DepreciationEntry, error) {
	entriesTable, err := s.depEntries(schema)
	if err != nil {
		return nil, err
	}

	// Confirm asset belongs to tenant.
	if _, err := s.GetAsset(ctx, schema, tenantID, assetID); err != nil {
		return nil, err
	}
	var entries []DepreciationEntry
	if err := entriesTable.WithContext(ctx).
		Where("asset_id = ? AND tenant_id = ?", assetID, tenantID).
		Order("period_start").Find(&entries).Error; err != nil {
		return nil, fmt.Errorf("list depreciation entries: %w", err)
	}
	return entries, nil
}

// --- journal helpers ---

func (s *Service) recordDepreciationJournal(ctx context.Context, schema, tenantID string, asset *FixedAsset, entry *DepreciationEntry) (*string, error) {
	expID := derefTrim(asset.DepreciationExpenseAccountID)
	accID := derefTrim(asset.AccumulatedDepreciationAcctID)
	if expID == "" || accID == "" {
		return nil, fmt.Errorf("%w: depreciation expense and accumulated depreciation accounts are required", ErrAccountingInvalid)
	}

	expAcct, err := s.ledger.GetAccount(ctx, schema, tenantID, expID)
	if err != nil {
		return nil, fmt.Errorf("%w: load depreciation expense account: %v", ErrAccountingInvalid, err)
	}
	if expAcct.AccountType != accounting.AccountTypeExpense {
		return nil, fmt.Errorf("%w: depreciation expense account must be EXPENSE", ErrAccountingInvalid)
	}
	accumAcct, err := s.ledger.GetAccount(ctx, schema, tenantID, accID)
	if err != nil {
		return nil, fmt.Errorf("%w: load accumulated depreciation account: %v", ErrAccountingInvalid, err)
	}
	if accumAcct.AccountType != accounting.AccountTypeAsset {
		return nil, fmt.Errorf("%w: accumulated depreciation account must be ASSET", ErrAccountingInvalid)
	}

	desc := depreciationDesc(asset)
	sourceID := entry.ID
	je, err := s.ledger.CreateJournalEntry(ctx, schema, tenantID, &accounting.CreateJournalEntryRequest{
		EntryDate:   entry.PeriodEnd,
		Description: desc,
		Reference:   depreciationRef(asset, entry),
		SourceType:  accounting.SourceTypeAssetDepreciation,
		SourceID:    &sourceID,
		UserID:      entry.CreatedBy,
		Lines: []accounting.CreateJournalEntryLineReq{
			{AccountID: expID, Description: desc, DebitAmount: entry.DepreciationAmount, CreditAmount: decimal.Zero},
			{AccountID: accID, Description: desc, DebitAmount: decimal.Zero, CreditAmount: entry.DepreciationAmount},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create depreciation journal: %w", err)
	}
	if err := s.ledger.PostJournalEntry(ctx, schema, tenantID, je.ID, entry.CreatedBy, "Fixed asset depreciation"); err != nil {
		return nil, fmt.Errorf("post depreciation journal: %w", err)
	}
	return &je.ID, nil
}

func (s *Service) recordDisposalJournal(ctx context.Context, schema, tenantID string, asset *FixedAsset, req *DisposeAssetRequest) (*string, error) {
	assetAcctID := derefTrim(asset.AssetAccountID)
	accumAcctID := derefTrim(asset.AccumulatedDepreciationAcctID)
	if assetAcctID == "" || accumAcctID == "" {
		return nil, fmt.Errorf("%w: asset and accumulated depreciation accounts are required for disposal posting", ErrAccountingInvalid)
	}
	if asset.PurchaseCost.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("%w: asset purchase cost must be positive for disposal posting", ErrAccountingInvalid)
	}

	if err := s.requireAccountType(ctx, schema, tenantID, assetAcctID, "asset account", accounting.AccountTypeAsset); err != nil {
		return nil, err
	}
	if err := s.requireAccountType(ctx, schema, tenantID, accumAcctID, "accumulated depreciation account", accounting.AccountTypeAsset); err != nil {
		return nil, err
	}

	procAcctID := derefTrim(req.DisposalProceedsAccountID)
	gainLossID := derefTrim(req.DisposalGainLossAccountID)

	if req.DisposalProceeds.GreaterThan(decimal.Zero) {
		if procAcctID == "" {
			return nil, fmt.Errorf("%w: disposal proceeds account is required when proceeds are recorded", ErrAccountingInvalid)
		}
		if err := s.requireAccountType(ctx, schema, tenantID, procAcctID, "disposal proceeds account", accounting.AccountTypeAsset); err != nil {
			return nil, err
		}
	}

	bookValue := asset.PurchaseCost.Sub(asset.AccumulatedDepreciation)
	gainLoss := req.DisposalProceeds.Sub(bookValue)

	if !gainLoss.IsZero() && gainLossID == "" {
		return nil, fmt.Errorf("%w: disposal gain/loss account is required when disposal differs from book value", ErrAccountingInvalid)
	}
	if gainLoss.GreaterThan(decimal.Zero) {
		if err := s.requireAccountType(ctx, schema, tenantID, gainLossID, "disposal gain account", accounting.AccountTypeRevenue); err != nil {
			return nil, err
		}
	} else if gainLoss.LessThan(decimal.Zero) {
		if err := s.requireAccountType(ctx, schema, tenantID, gainLossID, "disposal loss account", accounting.AccountTypeExpense); err != nil {
			return nil, err
		}
	}

	desc := disposalDesc(asset)
	var lines []accounting.CreateJournalEntryLineReq
	if asset.AccumulatedDepreciation.GreaterThan(decimal.Zero) {
		lines = append(lines, accounting.CreateJournalEntryLineReq{AccountID: accumAcctID, Description: desc, DebitAmount: asset.AccumulatedDepreciation, CreditAmount: decimal.Zero})
	}
	if req.DisposalProceeds.GreaterThan(decimal.Zero) {
		lines = append(lines, accounting.CreateJournalEntryLineReq{AccountID: procAcctID, Description: desc, DebitAmount: req.DisposalProceeds, CreditAmount: decimal.Zero})
	}
	if gainLoss.LessThan(decimal.Zero) {
		lines = append(lines, accounting.CreateJournalEntryLineReq{AccountID: gainLossID, Description: desc, DebitAmount: gainLoss.Abs(), CreditAmount: decimal.Zero})
	}
	lines = append(lines, accounting.CreateJournalEntryLineReq{AccountID: assetAcctID, Description: desc, DebitAmount: decimal.Zero, CreditAmount: asset.PurchaseCost})
	if gainLoss.GreaterThan(decimal.Zero) {
		lines = append(lines, accounting.CreateJournalEntryLineReq{AccountID: gainLossID, Description: desc, DebitAmount: decimal.Zero, CreditAmount: gainLoss})
	}

	sourceID := asset.ID
	je, err := s.ledger.CreateJournalEntry(ctx, schema, tenantID, &accounting.CreateJournalEntryRequest{
		EntryDate:   req.DisposalDate,
		Description: desc,
		Reference:   disposalRef(asset, req.DisposalDate),
		SourceType:  accounting.SourceTypeAssetDisposal,
		SourceID:    &sourceID,
		UserID:      req.UserID,
		Lines:       lines,
	})
	if err != nil {
		return nil, fmt.Errorf("create disposal journal: %w", err)
	}
	if err := s.ledger.PostJournalEntry(ctx, schema, tenantID, je.ID, req.UserID, "Fixed asset disposal"); err != nil {
		return nil, fmt.Errorf("post disposal journal: %w", err)
	}
	return &je.ID, nil
}

func (s *Service) requireAccountType(ctx context.Context, schema, tenantID, id, label string, want accounting.AccountType) error {
	acct, err := s.ledger.GetAccount(ctx, schema, tenantID, id)
	if err != nil {
		return fmt.Errorf("%w: load %s: %v", ErrAccountingInvalid, label, err)
	}
	if acct.AccountType != want {
		return fmt.Errorf("%w: %s must be %s", ErrAccountingInvalid, label, want)
	}
	return nil
}

// --- helpers ---

func applyDefaultsFromCategory(a *FixedAsset, cat *AssetCategory) {
	if a.DepreciationMethod == "" {
		if cat != nil && cat.DepreciationMethod != "" {
			a.DepreciationMethod = cat.DepreciationMethod
		} else {
			a.DepreciationMethod = DepreciationStraightLine
		}
	}
	if a.UsefulLifeMonths <= 0 {
		if cat != nil && cat.DefaultUsefulLifeMonths > 0 {
			a.UsefulLifeMonths = cat.DefaultUsefulLifeMonths
		} else {
			a.UsefulLifeMonths = 60
		}
	}
	if a.ResidualValue.IsZero() && cat != nil && cat.DefaultResidualValuePercent.GreaterThan(decimal.Zero) {
		a.ResidualValue = a.PurchaseCost.Mul(cat.DefaultResidualValuePercent).Div(decimal.NewFromInt(100)).Round(2)
	}
	if cat != nil {
		if a.AssetAccountID == nil {
			a.AssetAccountID = cat.AssetAccountID
		}
		if a.DepreciationExpenseAccountID == nil {
			a.DepreciationExpenseAccountID = cat.DepreciationExpenseAccountID
		}
		if a.AccumulatedDepreciationAcctID == nil {
			a.AccumulatedDepreciationAcctID = cat.AccumulatedDepreciationAcctID
		}
	}
}

func isValidDisposalMethod(m DisposalMethod) bool {
	switch m {
	case DisposalSold, DisposalScrapped, DisposalDonated, DisposalLost:
		return true
	}
	return false
}

func derefTrim(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func ptrIfNotEmpty(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func depreciationDesc(a *FixedAsset) string {
	num := strings.TrimSpace(a.AssetNumber)
	name := strings.TrimSpace(a.Name)
	if num != "" && name != "" {
		return fmt.Sprintf("Depreciation %s - %s", num, name)
	}
	if num != "" {
		return "Depreciation " + num
	}
	if name != "" {
		return "Depreciation " + name
	}
	return "Depreciation asset " + a.ID
}

func depreciationRef(a *FixedAsset, e *DepreciationEntry) string {
	num := strings.TrimSpace(a.AssetNumber)
	if num == "" {
		num = a.ID
	}
	period := e.PeriodEnd.Format("2006-01")
	if period == "0001-01" {
		return num
	}
	return num + "-" + period
}

func disposalDesc(a *FixedAsset) string {
	num := strings.TrimSpace(a.AssetNumber)
	name := strings.TrimSpace(a.Name)
	if num != "" && name != "" {
		return fmt.Sprintf("Disposal %s - %s", num, name)
	}
	if num != "" {
		return "Disposal " + num
	}
	if name != "" {
		return "Disposal " + name
	}
	return "Disposal asset " + a.ID
}

func disposalRef(a *FixedAsset, date time.Time) string {
	num := strings.TrimSpace(a.AssetNumber)
	if num == "" {
		num = a.ID
	}
	if date.IsZero() {
		return num
	}
	return num + "-" + date.Format("2006-01-02")
}
