//go:build ee && integration

package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestRecurringCopyPreservesPricingTerms(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "SUPPLIER", nil)
	status, body := e.do("POST", "/invoices", fmt.Sprintf(`{"invoice_type":"PURCHASE","contact_id":%q,"issue_date":"2026-03-01","currency":"USD","exchange_rate":"1.35","lines":[{"description":"Imported services","quantity":"1","unit_price":"100","tax_treatment":"REVERSE_CHARGE","tax_code":"HST13"}]}`, contact))
	require.Equal(t, 201, status, string(body))
	type invoiceAmounts struct {
		ID           string
		ExchangeRate decimal.Decimal `json:"exchange_rate"`
		BaseTotal    decimal.Decimal `json:"base_total"`
		Lines        []struct {
			TaxTreatment string `json:"tax_treatment"`
		}
	}
	var source invoiceAmounts
	require.NoError(t, json.Unmarshal(body, &source))
	status, body = e.do("POST", "/recurring-invoices/from-invoice/"+source.ID, `{"name":"Imported services","frequency":"MONTHLY","start_date":"2026-04-01"}`)
	require.Equal(t, 201, status, string(body))
	var template recurringDoc
	require.NoError(t, json.Unmarshal(body, &template))
	id := e.generateRecurring(t, template.ID, 200).GeneratedInvoiceID
	status, body = e.do("GET", "/invoices/"+id, "")
	require.Equal(t, 200, status, string(body))
	var generated invoiceAmounts
	require.NoError(t, json.Unmarshal(body, &generated))
	require.True(t, source.BaseTotal.Equal(generated.BaseTotal))
	require.True(t, source.ExchangeRate.Equal(generated.ExchangeRate))
	require.Len(t, generated.Lines, 1)
	require.Equal(t, "REVERSE_CHARGE", generated.Lines[0].TaxTreatment)
}

func TestRecurringPricingReviewBlocksBlindResume(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	status, body := e.do("POST", "/recurring-invoices", fmt.Sprintf(`{"name":"Legacy","contact_id":%q,"frequency":"MONTHLY","start_date":"2026-01-01","lines":[{"description":"Service","quantity":"1","unit_price":"10","tax_code":"HST13"}]}`, contact))
	require.Equal(t, 201, status, string(body))
	var template recurringDoc
	require.NoError(t, json.Unmarshal(body, &template))
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".recurring_invoices SET is_active=false, pricing_review_required=true WHERE id=?", template.ID).Error)
	path := "/recurring-invoices/" + template.ID
	status, body = e.do("POST", path+"/resume", "")
	require.Equal(t, 400, status, string(body))
	status, body = e.do("PUT", path, `{"exchange_rate":"1.2","lines":[{"description":"Service","quantity":"1","unit_price":"10","tax_code":"HST13","tax_treatment":"STANDARD"}]}`)
	require.Equal(t, 200, status, string(body))
	status, body = e.do("POST", path+"/resume", "")
	require.Less(t, status, 300, string(body))
}

func TestRecurringCopyRejectsInvalidSourceRate(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	status, body := e.do("POST", "/invoices", fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"issue_date":"2026-03-01","currency":"USD","exchange_rate":"1.35","lines":[{"description":"Service","quantity":"1","unit_price":"100","tax_code":"HST13"}]}`, contact))
	require.Equal(t, 201, status, string(body))
	var source invoiceDoc
	require.NoError(t, json.Unmarshal(body, &source))
	for _, rate := range []int{0, -1} {
		require.NoError(t, e.db.Exec("UPDATE "+e.schema+".invoices SET exchange_rate = ? WHERE id = ?", rate, source.ID).Error)
		status, body = e.do("POST", "/recurring-invoices/from-invoice/"+source.ID, `{"name":"Service","frequency":"MONTHLY","start_date":"2026-04-01"}`)
		require.Equal(t, 400, status, string(body))
		require.Contains(t, string(body), "source invoice exchange rate must be positive")
	}
	var count int64
	require.NoError(t, e.db.Table(e.schema+".recurring_invoices").Count(&count).Error)
	require.Zero(t, count)
}

func TestRecurringPricingMigrationPausesInvalidSourceRate(t *testing.T) {
	ctx := t.Context()
	pool := testutil.SetupTestDB(t)
	current := Module()
	files, err := fs.Glob(current.TenantMigrations, "*.sql")
	require.NoError(t, err)
	legacyFiles := fstest.MapFS{}
	for _, name := range files {
		if name == "012_recurring_amounts.sql" {
			break
		}
		data, err := fs.ReadFile(current.TenantMigrations, name)
		require.NoError(t, err)
		legacyFiles[name] = &fstest.MapFile{Data: data}
	}
	legacy := current
	legacy.TenantMigrations = legacyFiles
	firm := testutil.CreateTestTenant(t, pool, func(ctx context.Context, tx pgx.Tx, schema string) error {
		return database.MigrateTenantSchema(ctx, tx, schema, map[string]moduleapi.Module{ID: legacy})
	})
	schema := pgx.Identifier{firm.SchemaName}.Sanitize()
	contact, actor, invoice, template := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	_, err = pool.Exec(ctx, "INSERT INTO "+schema+".contacts (id,tenant_id,name,contact_type) VALUES ($1,$2,'Fixture','CUSTOMER')", contact, firm.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "INSERT INTO "+schema+".invoices (id,tenant_id,contact_id,invoice_number,invoice_type,issue_date,due_date,currency,exchange_rate,created_by) VALUES ($1,$2,$3,'INV-FIXTURE','SALES','2026-03-01','2026-04-01','USD',0,$4)", invoice, firm.ID, contact, actor)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "INSERT INTO "+schema+".recurring_invoices (id,tenant_id,contact_id,source_invoice_id,source_state,name,currency,frequency,start_date,next_generation_date,created_by) VALUES ($1,$2,$3,$4,'invoice','Fixture','USD','MONTHLY','2026-04-01','2026-04-01',$5)", template, firm.ID, contact, invoice, actor)
	require.NoError(t, err)
	require.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return database.MigrateTenantSchema(ctx, tx, firm.SchemaName, map[string]moduleapi.Module{ID: current})
	}))
	var active, review bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT is_active,pricing_review_required FROM "+schema+".recurring_invoices WHERE id=$1", template).Scan(&active, &review))
	require.False(t, active)
	require.True(t, review)
}
