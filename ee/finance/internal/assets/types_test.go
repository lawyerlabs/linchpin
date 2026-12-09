package assets

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestCalculateMonthlyDepreciation(t *testing.T) {
	for _, tc := range []struct {
		name, cost, residual, book, want string
		months                           int
		method                           DepreciationMethod
	}{
		{"straight line", "1200", "0", "1200", "20", 60, DepreciationStraightLine},
		{"residual", "1200", "200", "1200", "16.67", 60, DepreciationStraightLine},
		{"zero life", "1200", "0", "1200", "0", 0, DepreciationStraightLine},
		{"declining 18 months", "1200", "0", "1200", "133.33", 18, DepreciationDecliningBalance},
		{"declining 6 months", "1200", "0", "1200", "400", 6, DepreciationDecliningBalance},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := FixedAsset{PurchaseCost: decimal.RequireFromString(tc.cost), ResidualValue: decimal.RequireFromString(tc.residual), BookValue: decimal.RequireFromString(tc.book), UsefulLifeMonths: tc.months, DepreciationMethod: tc.method}
			require.True(t, decimal.RequireFromString(tc.want).Equal(a.CalculateMonthlyDepreciation()))
		})
	}
}
