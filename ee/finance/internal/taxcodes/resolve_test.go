package taxcodes_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes/taxcodestest"
)

var (
	ctx   = context.Background()
	day   = time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC)
	rate  = func(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }
	strip = func(s *taxcodes.LineTax) string {
		if s == nil || s.Code == nil {
			return ""
		}
		return s.Code.Code + "@" + s.Rate.String()
	}
)

func TestResolveLineNamedCode(t *testing.T) {
	svc, repo := taxcodestest.Standard()

	got, err := svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{CodeID: "tc-hst", Date: day})
	require.NoError(t, err)
	assert.Equal(t, "HST13@13", strip(got))

	got, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{Code: " zero ", Date: day})
	require.NoError(t, err)
	assert.Equal(t, "ZERO@0", strip(got), "codes are matched case-insensitively and trimmed")

	_, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{CodeID: "tc-hst", Rate: rate("5"), Date: day})
	assert.ErrorContains(t, err, "conflicts with tax code HST13")

	_, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{CodeID: "tc-sales", Purchase: true, Date: day})
	assert.ErrorContains(t, err, "cannot be used on this kind of document")

	repo.Add("tc-old", "OLD", taxcodes.KindTaxable, "15", taxcodes.AppliesToBoth).IsActive = false
	_, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{CodeID: "tc-old", Date: day})
	assert.ErrorContains(t, err, "inactive")

	_, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{Code: "NOPE", Date: day})
	assert.ErrorIs(t, err, taxcodes.ErrNotFound)
}

func TestResolveLineDefaults(t *testing.T) {
	svc, repo := taxcodestest.Standard()
	repo.SetContactDefault("customer", "tc-exempt")
	repo.SetAccountDefault("revenue", "tc-hst")
	repo.SetContactDefault("supplier", "tc-sales")

	got, err := svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{ContactID: "customer", AccountID: "revenue", Date: day})
	require.NoError(t, err)
	assert.Equal(t, "EXEMPT@0", strip(got), "the contact default wins over the account default")

	got, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{ContactID: "supplier", AccountID: "revenue", Purchase: true, Date: day})
	require.NoError(t, err)
	assert.Equal(t, "HST13@13", strip(got), "a default that cannot be used on the document is skipped")

	got, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{ContactID: "customer", AccountID: "revenue", Rate: rate("13"), Date: day})
	require.NoError(t, err)
	assert.Equal(t, "HST13@13", strip(got), "with a bare rate, only a default at that rate is taken")

	_, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{ContactID: "nobody", Date: day})
	assert.ErrorIs(t, err, taxcodes.ErrNoTaxCode)
}

func TestResolveLineNeverInfersTreatmentFromAnAmbiguousRate(t *testing.T) {
	svc, repo := taxcodestest.Standard()

	_, err := svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{Rate: rate("0"), Date: day})
	assert.ErrorContains(t, err, "matches tax codes EXEMPT, OUT, ZERO; name the tax code")

	_, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{Rate: rate("13"), Date: day})
	assert.ErrorContains(t, err, "matches tax codes HST13, SALESONLY", "a sales line can use either 13% code")

	got, err := svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{Rate: rate("13"), Purchase: true, Date: day})
	assert.ErrorContains(t, err, "HST13, PURCHASEONLY")
	assert.Nil(t, got)

	_, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{Rate: rate("22"), Date: day})
	assert.ErrorContains(t, err, "no active tax code has a rate of 22%")

	repo.Add("tc-gst", "GST5", taxcodes.KindTaxable, "5", taxcodes.AppliesToBoth)
	got, err = svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{Rate: rate("5"), Date: day})
	require.NoError(t, err)
	assert.Equal(t, "GST5@5", strip(got), "a rate that matches exactly one code resolves to it")
}

func TestRateHistoryFollowsTheDocumentDate(t *testing.T) {
	svc, _ := taxcodestest.Standard()

	_, err := svc.Update(ctx, "s", "tenant-1", "tc-hst", &taxcodes.UpdateRequest{Rate: rate("15")})
	assert.ErrorContains(t, err, "rate_effective_from is required")

	effective := "2026-07-01"
	code, err := svc.Update(ctx, "s", "tenant-1", "tc-hst", &taxcodes.UpdateRequest{Rate: rate("15"), RateEffectiveFrom: &effective})
	require.NoError(t, err)
	require.Len(t, code.RateHistory, 1)
	assert.Nil(t, code.RateHistory[0].ValidFrom)
	assert.Equal(t, "2026-06-30", code.RateHistory[0].ValidTo.Format("2006-01-02"))

	for date, want := range map[string]string{"2020-01-01": "13", "2026-06-30": "13", "2026-07-01": "15", "2030-01-01": "15"} {
		d, _ := time.Parse("2006-01-02", date)
		got, err := svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{CodeID: "tc-hst", Date: d.Add(23 * time.Hour)})
		require.NoError(t, err)
		assert.Equal(t, want, got.Rate.String(), date)
	}

	june := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	got, err := svc.ResolveLine(ctx, "s", "tenant-1", taxcodes.LineQuery{Rate: rate("13"), Purchase: true, Date: june})
	assert.ErrorContains(t, err, "PURCHASEONLY", "bare-rate matching uses the rate on the document date")
	assert.Nil(t, got)

	early := "2026-07-01"
	_, err = svc.Update(ctx, "s", "tenant-1", "tc-hst", &taxcodes.UpdateRequest{Rate: rate("14"), RateEffectiveFrom: &early})
	assert.ErrorContains(t, err, "must be after 2026-07-01")

	later := "2027-01-01"
	code, err = svc.Update(ctx, "s", "tenant-1", "tc-hst", &taxcodes.UpdateRequest{Rate: rate("14"), RateEffectiveFrom: &later})
	require.NoError(t, err)
	require.Len(t, code.RateHistory, 2)
	assert.Equal(t, "2026-07-01", code.RateHistory[1].ValidFrom.Format("2006-01-02"))
	assert.Equal(t, "15", code.RateOn(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)).String())
	assert.Equal(t, "14", code.RateOn(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)).String())

	same := decimal.NewFromInt(14)
	code, err = svc.Update(ctx, "s", "tenant-1", "tc-hst", &taxcodes.UpdateRequest{Rate: &same})
	require.NoError(t, err, "sending the current rate again is not a change")
	assert.Len(t, code.RateHistory, 2)
}
