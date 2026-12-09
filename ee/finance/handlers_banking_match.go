package finance

import (
	"net/http"
	"strconv"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/banking"
)

// ---- match rules ----

func listBankMatchRules(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	q := r.URL.Query()
	f := &banking.BankMatchRuleFilter{
		BankAccountID: q.Get("bank_account_id"),
		ActiveOnly:    q.Get("active_only") == "true",
		IncludeGlobal: q.Get("include_global") == "true",
	}
	list, err := c.banking().ListBankMatchRules(r.Context(), c.schema, c.tenantID, f)
	return http.StatusOK, list, err
}

func createBankMatchRule(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var req banking.CreateBankMatchRuleRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	rule, err := c.banking().CreateBankMatchRule(r.Context(), c.schema, c.tenantID, &req)
	return http.StatusCreated, rule, err
}

func getBankMatchRule(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "ruleID")
	if err != nil {
		return 0, nil, err
	}
	rule, err := c.banking().GetBankMatchRule(r.Context(), c.schema, c.tenantID, id)
	return http.StatusOK, rule, err
}

func updateBankMatchRule(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "ruleID")
	if err != nil {
		return 0, nil, err
	}
	var req banking.UpdateBankMatchRuleRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	rule, err := c.banking().UpdateBankMatchRule(r.Context(), c.schema, c.tenantID, id, &req)
	return http.StatusOK, rule, err
}

func deleteBankMatchRule(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "ruleID")
	if err != nil {
		return 0, nil, err
	}
	err = c.banking().DeleteBankMatchRule(r.Context(), c.schema, c.tenantID, id)
	return http.StatusNoContent, nil, err
}

// ---- match / unmatch (payment) ----

func matchBankTransaction(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "transactionID")
	if err != nil {
		return 0, nil, err
	}
	var req banking.MatchTransactionRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	err = c.banking().MatchTransaction(r.Context(), c.schema, c.tenantID, c.userID, id, req.PaymentID)
	return http.StatusNoContent, nil, err
}

func unmatchBankTransaction(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "transactionID")
	if err != nil {
		return 0, nil, err
	}
	err = c.banking().UnmatchTransaction(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusNoContent, nil, err
}

// ---- match / unmatch (journal) ----

func matchBankJournal(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "transactionID")
	if err != nil {
		return 0, nil, err
	}
	var req banking.MatchTransactionRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	err = c.banking().MatchJournal(r.Context(), c.schema, c.tenantID, id, req.JournalNumber, c.userID)
	return http.StatusNoContent, nil, err
}

func unmatchBankJournal(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "transactionID")
	if err != nil {
		return 0, nil, err
	}
	var req banking.UnmatchJournalRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	err = c.banking().UnmatchJournal(r.Context(), c.schema, c.tenantID, id, req.Reason, c.userID)
	return http.StatusNoContent, nil, err
}

// ---- transfer ----

func matchBankTransfer(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "transactionID")
	if err != nil {
		return 0, nil, err
	}
	var req banking.TransferMatchRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	err = c.banking().MatchTransfer(r.Context(), c.schema, c.tenantID, c.userID, id, req.CounterpartyTransactionID)
	return http.StatusNoContent, nil, err
}

// ---- suggestions / auto-match ----

func getMatchSuggestions(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "transactionID")
	if err != nil {
		return 0, nil, err
	}
	suggestions, err := c.banking().GetMatchSuggestions(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, suggestions, err
}

func autoMatchTransactions(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	acctID, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	minConf := 0.7
	if v := r.URL.Query().Get("min_confidence"); v != "" {
		f, parseErr := strconv.ParseFloat(v, 64)
		if parseErr != nil || f < 0 || f > 1 {
			return 0, nil, badRequest("min_confidence must be a number between 0 and 1")
		}
		minConf = f
	}
	count, err := c.banking().AutoMatchTransactions(r.Context(), c.schema, c.tenantID, c.userID, acctID, minConf)
	return http.StatusOK, map[string]int{"matched": count}, err
}

// ---- create payment from transaction ----

func createPaymentFromTransaction(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "transactionID")
	if err != nil {
		return 0, nil, err
	}
	paymentID, err := c.banking().CreatePaymentFromTransaction(r.Context(), c.schema, c.tenantID, c.userID, id)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, map[string]string{"payment_id": paymentID}, nil
}

// ---- reconciliations ----

func listReconciliations(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	acctID := r.URL.Query().Get("bank_account_id")
	list, err := c.banking().ListReconciliations(r.Context(), c.schema, c.tenantID, acctID)
	return http.StatusOK, list, err
}

func saveDraftReconciliation(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var req banking.CreateReconciliationRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	id := ""
	status := http.StatusCreated
	if r.Method == http.MethodPut {
		var err error
		id, err = pathUUID(r, "reconciliationID")
		if err != nil {
			return 0, nil, err
		}
		status = http.StatusOK
	}
	rec, err := c.banking().SaveDraftReconciliation(r.Context(), c.schema, c.tenantID, c.userID, id, &req)
	return status, rec, err
}

func getReconciliation(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "reconciliationID")
	if err != nil {
		return 0, nil, err
	}
	rec, err := c.banking().GetReconciliation(r.Context(), c.schema, c.tenantID, c.userID, id)
	if err == nil && r.URL.Query().Get("preview") == "true" {
		err = c.banking().PreviewReconciliation(r.Context(), c.schema, c.tenantID, c.userID, rec)
	}
	return http.StatusOK, rec, err
}

func completeReconciliation(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "reconciliationID")
	if err != nil {
		return 0, nil, err
	}
	var req banking.CompleteStatementRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	rec, err := c.banking().CompleteReconciliation(r.Context(), c.schema, c.tenantID, id, c.userID, &req)
	return http.StatusOK, rec, err
}
