//go:build integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestTaxCodeRoutes(t *testing.T) {
	e := newLedgerEnv(t)

	status, body := e.do(http.MethodGet, "/tax-codes", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var codes []struct{ ID, Code string }
	require.NoError(t, json.Unmarshal(body, &codes))
	require.Len(t, codes, 4)

	status, body = e.do(http.MethodPost, "/tax-codes", `{"code":"gst5","name":"GST","kind":"TAXABLE","rate":"5"}`)
	require.Equal(t, http.StatusCreated, status, string(body))
	var gst struct{ ID, Code string }
	require.NoError(t, json.Unmarshal(body, &gst))
	require.Equal(t, "GST5", gst.Code)

	// Caller mistakes are 400, never 500.
	status, body = e.do(http.MethodPost, "/tax-codes", `{"code":"BAD","name":"Bad","kind":"EXEMPT","rate":"5"}`)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	status, _ = e.do(http.MethodPost, "/tax-codes", `{"code":"GST5","name":"dup","kind":"TAXABLE","rate":"5"}`)
	require.Equal(t, http.StatusBadRequest, status)
	status, body = e.do(http.MethodPut, "/tax-codes/"+gst.ID, `{"rate":"6"}`)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	status, _ = e.do(http.MethodPut, "/tax-codes/"+uuid.NewString(), `{"name":"x"}`)
	require.Equal(t, http.StatusNotFound, status)

	status, body = e.do(http.MethodPut, "/tax-codes/"+gst.ID, `{"rate":"6","rate_effective_from":"2027-01-01"}`)
	require.Equal(t, http.StatusOK, status, string(body))

	status, body = e.do(http.MethodPut, "/accounts/"+e.rev+"/tax-code", fmt.Sprintf(`{"tax_code_id":%q}`, gst.ID))
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.do(http.MethodPut, "/contacts/"+uuid.NewString()+"/tax-code", fmt.Sprintf(`{"tax_code_id":%q}`, gst.ID))
	require.Equal(t, http.StatusBadRequest, status, "unknown contact: %s", body)

	status, body = e.do(http.MethodGet, "/tax-codes/defaults", "")
	require.Equal(t, http.StatusOK, status)
	var defaults struct{ Accounts map[string]string }
	require.NoError(t, json.Unmarshal(body, &defaults))
	require.Equal(t, gst.ID, defaults.Accounts[e.rev])
}
