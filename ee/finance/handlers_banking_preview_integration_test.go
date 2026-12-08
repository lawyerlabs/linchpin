//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestReconciliationPreviewEnforcesLedgerMatterAccess(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.createBankAcct(t, "Preview account", "PROOF", "CAD", &e.cash)
	journal := e.createEntry("2026-11-20", "100")
	status, body := e.do(http.MethodPost, "/journal-entries/"+journal+"/post", `{"reason":"Fixture"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	rec := e.createReconciliation(t, fmt.Sprintf(`{"bank_account_id":%q,"statement_date":"2026-11-30","opening_balance":"0","closing_balance":"0"}`, acct.ID), http.StatusCreated)
	path := "/bank-reconciliations/" + rec.ID + "?preview=true"

	status, body = e.do(http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var reviewed struct {
		StatementProof struct {
			OutstandingLines []struct{ ID string } `json:"outstanding_lines"`
		} `json:"statement_proof"`
	}
	require.NoError(t, json.Unmarshal(body, &reviewed))
	require.Len(t, reviewed.StatementProof.OutstandingLines, 1)
	require.NotEmpty(t, reviewed.StatementProof.OutstandingLines[0].ID)
	restricted := true
	_, matter := e.seedClient(t, "CUSTOMER", &restricted)
	require.NoError(t, e.db.Exec(
		"INSERT INTO "+e.schema+".finance_journal_evidence (journal_entry_id,matter_id,tenant_id,document_id,linked_by) VALUES (?,?,?,?,?)",
		journal, matter, e.tenant.ID, uuid.NewString(), e.user).Error)
	accountant := e.as("accountant")
	status, body = accountant.do(http.MethodGet, path, "")
	require.Equal(t, http.StatusForbidden, status, string(body))
	require.NotContains(t, string(body), reviewed.StatementProof.OutstandingLines[0].ID)

	detail := "/bank-reconciliations/" + rec.ID
	status, body = e.do(http.MethodPost, detail+"/complete", fmt.Sprintf(`{"outstanding_line_ids":[%q]}`, reviewed.StatementProof.OutstandingLines[0].ID))
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.do(http.MethodGet, detail, "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), reviewed.StatementProof.OutstandingLines[0].ID)
	status, body = accountant.do(http.MethodGet, detail, "")
	require.Equal(t, http.StatusForbidden, status, string(body))
	require.NotContains(t, string(body), reviewed.StatementProof.OutstandingLines[0].ID)
	status, body = accountant.do(http.MethodGet, "/bank-reconciliations?bank_account_id="+acct.ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), rec.ID)
	require.NotContains(t, string(body), "statement_proof")
	require.NotContains(t, string(body), "reconciled_balance")
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".journal_entries SET description = 'relinked fixture' WHERE id = ?", journal).Error)
	// A later edit no longer locks everyone out: the frozen proof is served and flagged.
	status, body = e.do(http.MethodGet, detail, "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), reviewed.StatementProof.OutstandingLines[0].ID)
	require.Contains(t, string(body), `"proof_review":"CHANGED"`)
	status, body = accountant.do(http.MethodGet, detail, "")
	require.Equal(t, http.StatusForbidden, status, string(body))
	require.NotContains(t, string(body), reviewed.StatementProof.OutstandingLines[0].ID)
}
