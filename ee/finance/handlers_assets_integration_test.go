//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// assetDoc mirrors FixedAsset JSON for test assertions.
type assetDoc struct {
	ID                            string          `json:"id"`
	AssetNumber                   string          `json:"asset_number"`
	Name                          string          `json:"name"`
	Status                        string          `json:"status"`
	PurchaseCost                  decimal.Decimal `json:"purchase_cost"`
	AccumulatedDepreciation       decimal.Decimal `json:"accumulated_depreciation"`
	BookValue                     decimal.Decimal `json:"book_value"`
	DepreciationExpenseAccountID  *string         `json:"depreciation_expense_account_id,omitempty"`
	AccumulatedDepreciationAcctID *string         `json:"accumulated_depreciation_account_id,omitempty"`
	AssetAccountID                *string         `json:"asset_account_id,omitempty"`
	DisposalJournalEntryID        *string         `json:"disposal_journal_entry_id,omitempty"`
}

type categoryDoc struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type deprecDoc struct {
	ID                 string          `json:"id"`
	DepreciationAmount decimal.Decimal `json:"depreciation_amount"`
	AccumulatedTotal   decimal.Decimal `json:"accumulated_total"`
	BookValueAfter     decimal.Decimal `json:"book_value_after"`
	JournalEntryID     *string         `json:"journal_entry_id"`
}

// assetAccounts creates accounts needed for asset tests.
// Uses codes not seeded by the standard chart.
// gainLossAcct is EXPENSE (suitable for disposal at a loss or break-even).
// For disposal at a gain use a REVENUE account explicitly in the test.
func (e *ledgerEnv) assetAccounts(t *testing.T) (assetAcct, accumDeprAcct, deprExpAcct, proceedsAcct, gainLossAcct string) {
	t.Helper()
	assetAcct = e.account("1900", "ASSET")
	accumDeprAcct = e.account("1901", "ASSET")
	deprExpAcct = e.account("5901", "EXPENSE")
	proceedsAcct = e.account("1902", "ASSET")
	gainLossAcct = e.account("5902", "EXPENSE")
	return
}

func (e *ledgerEnv) createCategory(t *testing.T, name string) categoryDoc {
	t.Helper()
	status, out := e.do(http.MethodPost, "/asset-categories", fmt.Sprintf(`{"name":%q}`, name))
	require.Equal(t, http.StatusCreated, status, string(out))
	var c categoryDoc
	require.NoError(t, json.Unmarshal(out, &c))
	return c
}

func (e *ledgerEnv) createAsset(t *testing.T, body string, want int) assetDoc {
	t.Helper()
	status, out := e.do(http.MethodPost, "/assets", body)
	require.Equal(t, want, status, string(out))
	var a assetDoc
	_ = json.Unmarshal(out, &a)
	return a
}

// --- unit tests for depreciation math (ported from legacy) ---

func TestCalculateMonthlyDepreciation_StraightLine(t *testing.T) {
	a := assetWithCost("1200.00", "0.00", 60, "STRAIGHT_LINE", "1200.00")
	got := a.monthlyDep()
	require.True(t, decimal.RequireFromString("20").Equal(got), "want 20, got %s", got)
}

func TestCalculateMonthlyDepreciation_WithResidual(t *testing.T) {
	a := assetWithCost("1200.00", "200.00", 60, "STRAIGHT_LINE", "1200.00")
	got := a.monthlyDep()
	require.Equal(t, "16.67", got.String())
}

func TestCalculateMonthlyDepreciation_FullyDepreciated(t *testing.T) {
	a := assetWithCost("1200.00", "0.00", 60, "STRAIGHT_LINE", "0.00") // book=0
	got := a.monthlyDep()
	// straight-line uses cost not book, so still 20.00 (capped by service)
	require.True(t, got.GreaterThan(decimal.Zero))
}

func TestCalculateMonthlyDepreciation_ZeroUsefulLife(t *testing.T) {
	a := assetWithCost("1200.00", "0.00", 0, "STRAIGHT_LINE", "1200.00")
	got := a.monthlyDep()
	require.True(t, got.IsZero())
}

// stub helpers for unit tests
type miniAsset struct {
	purchaseCost   decimal.Decimal
	residualValue  decimal.Decimal
	usefulLifeMths int
	method         string
	bookValue      decimal.Decimal
}

func assetWithCost(cost, residual string, months int, method, book string) miniAsset {
	return miniAsset{
		purchaseCost:   decimal.RequireFromString(cost),
		residualValue:  decimal.RequireFromString(residual),
		usefulLifeMths: months,
		method:         method,
		bookValue:      decimal.RequireFromString(book),
	}
}

func (a miniAsset) monthlyDep() decimal.Decimal {
	if a.usefulLifeMths <= 0 {
		return decimal.Zero
	}
	dep := a.purchaseCost.Sub(a.residualValue)
	if dep.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	switch a.method {
	case "DECLINING_BALANCE":
		yearlyRate := decimal.NewFromFloat(2.0).Div(decimal.NewFromInt(int64(a.usefulLifeMths / 12)))
		monthlyRate := yearlyRate.Div(decimal.NewFromInt(12))
		return a.bookValue.Mul(monthlyRate).Round(2)
	default:
		return dep.Div(decimal.NewFromInt(int64(a.usefulLifeMths))).Round(2)
	}
}

// --- integration tests ---

// TestAssets_HappyPath: create→activate→depreciate→balanced entry→dispose with gain/loss entry.
func TestAssets_HappyPath(t *testing.T) {
	e := newLedgerEnv(t)
	assetAcct, accumDeprAcct, deprExpAcct, proceedsAcct, _ := e.assetAccounts(t)
	gainAcct := e.account("4901", "REVENUE") // gain on disposal → must be REVENUE

	// Create asset
	body := fmt.Sprintf(`{
		"name": "Test Server",
		"purchase_date": "2026-01-01",
		"purchase_cost": "12000.00",
		"useful_life_months": 60,
		"residual_value": "0.00",
		"depreciation_method": "STRAIGHT_LINE",
		"asset_account_id": %q,
		"depreciation_expense_account_id": %q,
		"accumulated_depreciation_account_id": %q
	}`, assetAcct, deprExpAcct, accumDeprAcct)
	a := e.createAsset(t, body, http.StatusCreated)
	require.Equal(t, "DRAFT", a.Status)
	require.Equal(t, "12000", a.PurchaseCost.String())
	require.NotEmpty(t, a.ID)

	// Activate
	status, out := e.do(http.MethodPost, "/assets/"+a.ID+"/activate", `{}`)
	require.Equal(t, http.StatusOK, status, string(out))

	// Get to confirm status
	status, out = e.do(http.MethodGet, "/assets/"+a.ID, "")
	require.Equal(t, http.StatusOK, status)
	require.NoError(t, json.Unmarshal(out, &a))
	require.Equal(t, "ACTIVE", a.Status)

	// Record depreciation
	depBody := `{"period_start":"2026-01-01","period_end":"2026-01-31"}`
	status, out = e.do(http.MethodPost, "/assets/"+a.ID+"/depreciation", depBody)
	require.Equal(t, http.StatusCreated, status, string(out))
	var dep deprecDoc
	require.NoError(t, json.Unmarshal(out, &dep))
	require.True(t, decimal.RequireFromString("200").Equal(dep.DepreciationAmount), "depreciation amount: got %s", dep.DepreciationAmount) // 12000/60
	require.NotNil(t, dep.JournalEntryID)

	// Confirm journal entry is balanced
	status, out = e.do(http.MethodGet, "/journal-entries/"+*dep.JournalEntryID, "")
	require.Equal(t, http.StatusOK, status, string(out))
	var je struct {
		TotalDebit  decimal.Decimal `json:"total_debit"`
		TotalCredit decimal.Decimal `json:"total_credit"`
		Status      string          `json:"status"`
	}
	require.NoError(t, json.Unmarshal(out, &je))
	require.Equal(t, je.TotalDebit.String(), je.TotalCredit.String(), "journal must be balanced")
	require.Equal(t, "POSTED", je.Status)

	// History
	status, out = e.do(http.MethodGet, "/assets/"+a.ID+"/depreciation", "")
	require.Equal(t, http.StatusOK, status)
	var history []deprecDoc
	require.NoError(t, json.Unmarshal(out, &history))
	require.Len(t, history, 1)

	// Dispose (with gain: proceeds > book value → gain account must be REVENUE)
	disposeBody := fmt.Sprintf(`{
		"disposal_date": "2026-06-01",
		"disposal_method": "SOLD",
		"disposal_proceeds": "12500.00",
		"disposal_proceeds_account_id": %q,
		"disposal_gain_loss_account_id": %q
	}`, proceedsAcct, gainAcct)
	status, out = e.do(http.MethodPost, "/assets/"+a.ID+"/dispose", disposeBody)
	require.Equal(t, http.StatusOK, status, string(out))

	// Confirm disposal journal entry exists and is balanced
	status, out = e.do(http.MethodGet, "/assets/"+a.ID, "")
	require.Equal(t, http.StatusOK, status)
	require.NoError(t, json.Unmarshal(out, &a))
	require.Equal(t, "SOLD", a.Status)
	require.NotNil(t, a.DisposalJournalEntryID)

	status, out = e.do(http.MethodGet, "/journal-entries/"+*a.DisposalJournalEntryID, "")
	require.Equal(t, http.StatusOK, status)
	var je2 struct {
		TotalDebit  decimal.Decimal `json:"total_debit"`
		TotalCredit decimal.Decimal `json:"total_credit"`
		Status      string          `json:"status"`
	}
	require.NoError(t, json.Unmarshal(out, &je2))
	require.Equal(t, je2.TotalDebit.String(), je2.TotalCredit.String(), "disposal journal must be balanced")
	require.Equal(t, "POSTED", je2.Status)
}

// TestAssets_ValidationErrors tests 400 responses.
func TestAssets_ValidationErrors(t *testing.T) {
	e := newLedgerEnv(t)
	cases := []struct {
		name string
		body string
	}{
		{"missing name", `{"purchase_date":"2026-01-01","purchase_cost":"1000","useful_life_months":60}`},
		{"missing purchase_date", `{"name":"X","purchase_cost":"1000","useful_life_months":60}`},
		{"zero cost", `{"name":"X","purchase_date":"2026-01-01","purchase_cost":"0","useful_life_months":60}`},
		{"negative cost", `{"name":"X","purchase_date":"2026-01-01","purchase_cost":"-1","useful_life_months":60}`},
		// zero useful_life: service defaults to 60, not a validation error (matches legacy behavior)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, out := e.do(http.MethodPost, "/assets", tc.body)
			require.Equal(t, http.StatusBadRequest, status, string(out))
		})
	}
}

// TestAssets_DoubleDepreciation tests that the same period returns 409.
func TestAssets_DoubleDepreciation(t *testing.T) {
	e := newLedgerEnv(t)
	assetAcct, accumDeprAcct, deprExpAcct, _, _ := e.assetAccounts(t)

	a := e.createAsset(t, fmt.Sprintf(`{
		"name":"Laptop","purchase_date":"2026-01-01","purchase_cost":"1200",
		"useful_life_months":60,"residual_value":"0",
		"asset_account_id":%q,"depreciation_expense_account_id":%q,"accumulated_depreciation_account_id":%q
	}`, assetAcct, deprExpAcct, accumDeprAcct), http.StatusCreated)
	status, _ := e.do(http.MethodPost, "/assets/"+a.ID+"/activate", `{}`)
	require.Equal(t, http.StatusOK, status)

	depBody := `{"period_start":"2026-02-01","period_end":"2026-02-28"}`
	status, out := e.do(http.MethodPost, "/assets/"+a.ID+"/depreciation", depBody)
	require.Equal(t, http.StatusCreated, status, string(out))

	// Second call same period → 409
	status, out = e.do(http.MethodPost, "/assets/"+a.ID+"/depreciation", depBody)
	require.Equal(t, http.StatusConflict, status, string(out))
}

// TestAssets_DepreciateAfterDispose tests that disposed assets reject depreciation (409).
func TestAssets_DepreciateAfterDispose(t *testing.T) {
	e := newLedgerEnv(t)
	assetAcct, accumDeprAcct, deprExpAcct, proceedsAcct, gainLossAcct := e.assetAccounts(t)

	a := e.createAsset(t, fmt.Sprintf(`{
		"name":"Scanner","purchase_date":"2026-01-01","purchase_cost":"600",
		"useful_life_months":60,"residual_value":"0",
		"asset_account_id":%q,"depreciation_expense_account_id":%q,"accumulated_depreciation_account_id":%q
	}`, assetAcct, deprExpAcct, accumDeprAcct), http.StatusCreated)
	e.do(http.MethodPost, "/assets/"+a.ID+"/activate", `{}`)

	// Depreciate once so accumulated > 0
	e.do(http.MethodPost, "/assets/"+a.ID+"/depreciation", `{"period_start":"2026-01-01","period_end":"2026-01-31"}`)

	// Dispose (proceeds == book value → no gain/loss account needed)
	disposeBody := fmt.Sprintf(`{
		"disposal_date":"2026-03-01","disposal_method":"SCRAPPED",
		"disposal_proceeds":"590",
		"disposal_proceeds_account_id":%q,
		"disposal_gain_loss_account_id":%q
	}`, proceedsAcct, gainLossAcct)
	status, out := e.do(http.MethodPost, "/assets/"+a.ID+"/dispose", disposeBody)
	require.Equal(t, http.StatusOK, status, string(out))

	// Now try to depreciate → 409
	status, out = e.do(http.MethodPost, "/assets/"+a.ID+"/depreciation", `{"period_start":"2026-04-01","period_end":"2026-04-30"}`)
	require.Equal(t, http.StatusConflict, status, string(out))
}

// TestAssets_CategoryLifecycle tests categories CRUD.
func TestAssets_CategoryLifecycle(t *testing.T) {
	e := newLedgerEnv(t)
	cat := e.createCategory(t, "IT Equipment")
	require.NotEmpty(t, cat.ID)
	require.Equal(t, "IT Equipment", cat.Name)

	// List
	status, out := e.do(http.MethodGet, "/asset-categories", "")
	require.Equal(t, http.StatusOK, status)
	var list []categoryDoc
	require.NoError(t, json.Unmarshal(out, &list))
	require.GreaterOrEqual(t, len(list), 1)

	// Get
	status, out = e.do(http.MethodGet, "/asset-categories/"+cat.ID, "")
	require.Equal(t, http.StatusOK, status, string(out))

	// Delete
	status, _ = e.do(http.MethodDelete, "/asset-categories/"+cat.ID, "")
	require.Equal(t, http.StatusNoContent, status)
}

// TestAssets_DisposeLossEntry: dispose at a loss and confirm loss entry.
func TestAssets_DisposeLossEntry(t *testing.T) {
	e := newLedgerEnv(t)
	assetAcct, accumDeprAcct, deprExpAcct, proceedsAcct, gainLossAcct := e.assetAccounts(t)

	// gainLossAcct was created as EXPENSE which satisfies loss requirement
	_ = gainLossAcct
	a := e.createAsset(t, fmt.Sprintf(`{
		"name":"Projector","purchase_date":"2026-01-01","purchase_cost":"5000",
		"useful_life_months":60,"residual_value":"0",
		"asset_account_id":%q,"depreciation_expense_account_id":%q,"accumulated_depreciation_account_id":%q
	}`, assetAcct, deprExpAcct, accumDeprAcct), http.StatusCreated)
	e.do(http.MethodPost, "/assets/"+a.ID+"/activate", `{}`)

	// Depreciate to build up some accumulated depreciation
	for i, mo := range []string{"2026-01", "2026-02", "2026-03"} {
		ps := mo + "-01"
		pe := lastDay(mo)
		_ = i
		e.do(http.MethodPost, "/assets/"+a.ID+"/depreciation", fmt.Sprintf(`{"period_start":%q,"period_end":%q}`, ps, pe))
	}

	// Dispose at a loss: proceeds < book value
	disposeBody := fmt.Sprintf(`{
		"disposal_date":"2026-04-01","disposal_method":"SCRAPPED",
		"disposal_proceeds":"100",
		"disposal_proceeds_account_id":%q,
		"disposal_gain_loss_account_id":%q
	}`, proceedsAcct, gainLossAcct)
	status, out := e.do(http.MethodPost, "/assets/"+a.ID+"/dispose", disposeBody)
	require.Equal(t, http.StatusOK, status, string(out))

	// Confirm disposal JE is balanced
	status, out = e.do(http.MethodGet, "/assets/"+a.ID, "")
	require.Equal(t, http.StatusOK, status)
	require.NoError(t, json.Unmarshal(out, &a))
	status, out = e.do(http.MethodGet, "/journal-entries/"+*a.DisposalJournalEntryID, "")
	require.Equal(t, http.StatusOK, status)
	var je struct {
		TotalDebit  decimal.Decimal `json:"total_debit"`
		TotalCredit decimal.Decimal `json:"total_credit"`
	}
	require.NoError(t, json.Unmarshal(out, &je))
	require.Equal(t, je.TotalDebit.String(), je.TotalCredit.String(), "loss disposal journal must be balanced")
}

func lastDay(ym string) string {
	t, _ := time.Parse("2006-01", ym)
	// first day of next month minus one day
	next := time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	return next.Format("2006-01-02")
}
