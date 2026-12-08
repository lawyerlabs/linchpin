package assets

import (
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

// AssetStatus represents the status of a fixed asset.
type AssetStatus string

const (
	AssetStatusDraft    AssetStatus = "DRAFT"
	AssetStatusActive   AssetStatus = "ACTIVE"
	AssetStatusDisposed AssetStatus = "DISPOSED"
	AssetStatusSold     AssetStatus = "SOLD"
)

// DepreciationMethod represents how an asset is depreciated.
type DepreciationMethod string

const (
	DepreciationStraightLine     DepreciationMethod = "STRAIGHT_LINE"
	DepreciationDecliningBalance DepreciationMethod = "DECLINING_BALANCE"
	DepreciationUnitsOfProd      DepreciationMethod = "UNITS_OF_PRODUCTION"
)

// DisposalMethod represents how an asset was disposed.
type DisposalMethod string

const (
	DisposalSold     DisposalMethod = "SOLD"
	DisposalScrapped DisposalMethod = "SCRAPPED"
	DisposalDonated  DisposalMethod = "DONATED"
	DisposalLost     DisposalMethod = "LOST"
)

// ErrNotFound is returned when an asset or category is not found.
var ErrNotFound = errors.New("asset not found")

// ErrInvalid is returned for validation failures (HTTP 400).
var ErrInvalid = errors.New("asset validation error")

// ErrStateConflict is returned when the asset state forbids the operation (HTTP 409).
var ErrStateConflict = errors.New("asset state conflict")

// ErrAccountingInvalid is returned when journal posting configuration is missing or wrong type.
var ErrAccountingInvalid = errors.New("asset accounting configuration is invalid")

// AssetCategory is a named set of defaults for a class of fixed assets.
type AssetCategory struct {
	ID                            string             `json:"id"`
	TenantID                      string             `json:"tenant_id"`
	Name                          string             `json:"name"`
	Description                   string             `json:"description,omitempty"`
	DepreciationMethod            DepreciationMethod `json:"depreciation_method"`
	DefaultUsefulLifeMonths       int                `json:"default_useful_life_months"`
	DefaultResidualValuePercent   decimal.Decimal    `json:"default_residual_value_percent"`
	AssetAccountID                *string            `json:"asset_account_id,omitempty"`
	DepreciationExpenseAccountID  *string            `json:"depreciation_expense_account_id,omitempty"`
	AccumulatedDepreciationAcctID *string            `json:"accumulated_depreciation_account_id,omitempty" gorm:"column:accumulated_depreciation_account_id"`
	CreatedAt                     time.Time          `json:"created_at"`
	UpdatedAt                     time.Time          `json:"updated_at"`
}

// FixedAsset is a depreciable fixed asset owned by the firm.
type FixedAsset struct {
	ID          string         `json:"id"`
	TenantID    string         `json:"tenant_id"`
	AssetNumber string         `json:"asset_number"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	CategoryID  *string        `json:"category_id,omitempty"`
	Category    *AssetCategory `json:"category,omitempty"`
	Status      AssetStatus    `json:"status"`

	// Purchase info
	PurchaseDate time.Time       `json:"purchase_date"`
	PurchaseCost decimal.Decimal `json:"purchase_cost"`
	SupplierID   *string         `json:"supplier_id,omitempty"`
	InvoiceID    *string         `json:"invoice_id,omitempty"`
	SerialNumber string          `json:"serial_number,omitempty"`
	Location     string          `json:"location,omitempty"`

	// Depreciation settings
	DepreciationMethod    DepreciationMethod `json:"depreciation_method"`
	UsefulLifeMonths      int                `json:"useful_life_months"`
	ResidualValue         decimal.Decimal    `json:"residual_value"`
	DepreciationStartDate *time.Time         `json:"depreciation_start_date,omitempty"`

	// Running totals
	AccumulatedDepreciation decimal.Decimal `json:"accumulated_depreciation"`
	BookValue               decimal.Decimal `json:"book_value"`
	LastDepreciationDate    *time.Time      `json:"last_depreciation_date,omitempty"`

	// Disposal info
	DisposalDate           *time.Time      `json:"disposal_date,omitempty"`
	DisposalMethod         *DisposalMethod `json:"disposal_method,omitempty"`
	DisposalProceeds       decimal.Decimal `json:"disposal_proceeds"`
	DisposalNotes          string          `json:"disposal_notes,omitempty"`
	DisposalJournalEntryID *string         `json:"disposal_journal_entry_id,omitempty"`

	// Account links (override or supplement category)
	AssetAccountID                *string `json:"asset_account_id,omitempty"`
	DepreciationExpenseAccountID  *string `json:"depreciation_expense_account_id,omitempty"`
	AccumulatedDepreciationAcctID *string `json:"accumulated_depreciation_account_id,omitempty" gorm:"column:accumulated_depreciation_account_id"`

	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// DepreciationEntry is a single period's depreciation charge.
type DepreciationEntry struct {
	ID                 string          `json:"id"`
	TenantID           string          `json:"tenant_id"`
	AssetID            string          `json:"asset_id"`
	DepreciationDate   time.Time       `json:"depreciation_date"`
	PeriodStart        time.Time       `json:"period_start"`
	PeriodEnd          time.Time       `json:"period_end"`
	DepreciationAmount decimal.Decimal `json:"depreciation_amount"`
	AccumulatedTotal   decimal.Decimal `json:"accumulated_total"`
	BookValueAfter     decimal.Decimal `json:"book_value_after"`
	JournalEntryID     *string         `json:"journal_entry_id,omitempty"`
	Notes              string          `json:"notes,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
	CreatedBy          string          `json:"created_by"`
}

// CalculateMonthlyDepreciation returns the amount to charge for one month.
func (a *FixedAsset) CalculateMonthlyDepreciation() decimal.Decimal {
	if a.UsefulLifeMonths <= 0 {
		return decimal.Zero
	}
	depreciable := a.PurchaseCost.Sub(a.ResidualValue)
	if depreciable.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	switch a.DepreciationMethod {
	case DepreciationDecliningBalance:
		// Double declining balance
		yearlyRate := decimal.NewFromFloat(2.0).Div(decimal.NewFromInt(int64(a.UsefulLifeMonths / 12)))
		monthlyRate := yearlyRate.Div(decimal.NewFromInt(12))
		return a.BookValue.Mul(monthlyRate).Round(2)
	default: // STRAIGHT_LINE and UNITS_OF_PRODUCTION fall back to straight-line
		return depreciable.Div(decimal.NewFromInt(int64(a.UsefulLifeMonths))).Round(2)
	}
}

// Validate checks required fields.
func (a *FixedAsset) Validate() error {
	if a.Name == "" {
		return errors.New("asset name is required")
	}
	if a.PurchaseDate.IsZero() {
		return errors.New("purchase date is required")
	}
	if a.PurchaseCost.LessThanOrEqual(decimal.Zero) {
		return errors.New("purchase cost must be positive")
	}
	if a.UsefulLifeMonths <= 0 {
		return errors.New("useful life must be positive")
	}
	if a.ResidualValue.LessThan(decimal.Zero) {
		return errors.New("residual value cannot be negative")
	}
	if a.ResidualValue.GreaterThan(a.PurchaseCost) {
		return errors.New("residual value cannot exceed purchase cost")
	}
	return nil
}

// --- request types ---

// CreateCategoryRequest is the payload for creating a category.
type CreateCategoryRequest struct {
	Name                          string             `json:"name"`
	Description                   string             `json:"description,omitempty"`
	DepreciationMethod            DepreciationMethod `json:"depreciation_method,omitempty"`
	DefaultUsefulLifeMonths       int                `json:"default_useful_life_months,omitempty"`
	DefaultResidualValuePercent   decimal.Decimal    `json:"default_residual_value_percent,omitempty"`
	AssetAccountID                *string            `json:"asset_account_id,omitempty"`
	DepreciationExpenseAccountID  *string            `json:"depreciation_expense_account_id,omitempty"`
	AccumulatedDepreciationAcctID *string            `json:"accumulated_depreciation_account_id,omitempty"`
}

// CreateAssetRequest is the payload for creating a fixed asset.
type CreateAssetRequest struct {
	Name                          string             `json:"name"`
	Description                   string             `json:"description,omitempty"`
	CategoryID                    *string            `json:"category_id,omitempty"`
	PurchaseDate                  time.Time          `json:"purchase_date"`
	PurchaseCost                  decimal.Decimal    `json:"purchase_cost"`
	SupplierID                    *string            `json:"supplier_id,omitempty"`
	SerialNumber                  string             `json:"serial_number,omitempty"`
	Location                      string             `json:"location,omitempty"`
	DepreciationMethod            DepreciationMethod `json:"depreciation_method,omitempty"`
	UsefulLifeMonths              int                `json:"useful_life_months,omitempty"`
	ResidualValue                 decimal.Decimal    `json:"residual_value,omitempty"`
	DepreciationStartDate         *time.Time         `json:"depreciation_start_date,omitempty"`
	AssetAccountID                *string            `json:"asset_account_id,omitempty"`
	DepreciationExpenseAccountID  *string            `json:"depreciation_expense_account_id,omitempty"`
	AccumulatedDepreciationAcctID *string            `json:"accumulated_depreciation_account_id,omitempty"`
	UserID                        string             `json:"-"`
}

// UpdateAssetRequest is the payload for updating a fixed asset.
type UpdateAssetRequest struct {
	Name                          string             `json:"name"`
	Description                   string             `json:"description,omitempty"`
	CategoryID                    *string            `json:"category_id,omitempty"`
	SerialNumber                  string             `json:"serial_number,omitempty"`
	Location                      string             `json:"location,omitempty"`
	DepreciationMethod            DepreciationMethod `json:"depreciation_method,omitempty"`
	UsefulLifeMonths              int                `json:"useful_life_months,omitempty"`
	ResidualValue                 decimal.Decimal    `json:"residual_value,omitempty"`
	AssetAccountID                *string            `json:"asset_account_id,omitempty"`
	DepreciationExpenseAccountID  *string            `json:"depreciation_expense_account_id,omitempty"`
	AccumulatedDepreciationAcctID *string            `json:"accumulated_depreciation_account_id,omitempty"`
}

// DisposeAssetRequest is the payload for disposing an asset.
type DisposeAssetRequest struct {
	DisposalDate              time.Time       `json:"disposal_date"`
	DisposalMethod            DisposalMethod  `json:"disposal_method"`
	DisposalProceeds          decimal.Decimal `json:"disposal_proceeds,omitempty"`
	DisposalNotes             string          `json:"disposal_notes,omitempty"`
	DisposalProceedsAccountID *string         `json:"disposal_proceeds_account_id,omitempty"`
	DisposalGainLossAccountID *string         `json:"disposal_gain_loss_account_id,omitempty"`
	UserID                    string          `json:"-"`
}

// RecordDepreciationRequest is the payload for recording one period of depreciation.
type RecordDepreciationRequest struct {
	PeriodStart time.Time `json:"period_start"`
	PeriodEnd   time.Time `json:"period_end"`
	UserID      string    `json:"-"`
}

// AssetFilter provides optional filters for listing assets.
type AssetFilter struct {
	Status     AssetStatus
	CategoryID string
	Search     string
}
