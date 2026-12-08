//go:build ee && integration

package finance

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReconciliationDraftCanBeCorrected(t *testing.T) {
	e := newLedgerEnv(t)
	account := e.bankAcctWithGL(t)
	payload := func(date, opening, closing string) string {
		return fmt.Sprintf(`{"bank_account_id":%q,"statement_date":%q,"opening_balance":%q,"closing_balance":%q}`, account.ID, date, opening, closing)
	}
	draft := e.createReconciliation(t, payload("2026-03-31", "0", "10"), 201)
	path := "/bank-reconciliations/" + draft.ID
	status, body := e.do("PUT", path, payload("2026-03-31", "0", "0"))
	require.Equal(t, 200, status, string(body))
	status, body = e.do("POST", path+"/complete", "{}")
	require.Equal(t, 200, status, string(body))
	status, _ = e.do("PUT", path, payload("2026-03-31", "0", "20"))
	require.Equal(t, 409, status)
	e.createReconciliation(t, payload("2026-03-30", "0", "0"), 400)
	e.createReconciliation(t, payload("2026-04-30", "10", "0"), 400)
	e.createReconciliation(t, payload("2026-04-30", "0", "0"), 201)
}
