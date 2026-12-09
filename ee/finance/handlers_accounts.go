package finance

import (
	"net/http"
	"strings"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
)

func listAccounts(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	accounts, err := c.svc.ListAccounts(r.Context(), c.schema, c.tenantID, activeOnly(r))
	return http.StatusOK, accounts, err
}

func accountHierarchy(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	rows, err := c.svc.GetAccountHierarchy(r.Context(), c.schema, c.tenantID, activeOnly(r))
	return http.StatusOK, rows, err
}

func getAccount(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	account, err := c.svc.GetAccount(r.Context(), c.schema, c.tenantID, id)
	return http.StatusOK, account, err
}

func createAccount(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var req accounting.CreateAccountRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	if strings.TrimSpace(req.Code) == "" || strings.TrimSpace(req.Name) == "" || req.AccountType == "" {
		return 0, nil, badRequest("Code, name, and account_type are required")
	}
	account, err := c.svc.CreateAccount(r.Context(), c.schema, c.tenantID, &req)
	return http.StatusCreated, account, err
}

func updateAccount(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	var req accounting.UpdateAccountRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	if strings.TrimSpace(req.Code) == "" || strings.TrimSpace(req.Name) == "" || req.AccountType == "" {
		return 0, nil, badRequest("Code, name, and account_type are required")
	}
	account, err := c.svc.UpdateAccount(r.Context(), c.schema, c.tenantID, id, &req)
	return http.StatusOK, account, err
}

func deactivateAccount(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	account, err := c.svc.DeactivateAccount(r.Context(), c.schema, c.tenantID, id)
	return http.StatusOK, account, err
}
