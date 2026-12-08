package finance

import (
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/banking"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/statements"
)

func (c *call) banking() *banking.Service {
	return banking.NewService(c.tx, c.svc)
}

// ---- bank accounts ----

func listBankAccounts(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	q := r.URL.Query()
	f := &banking.BankAccountFilter{}
	if v := q.Get("currency"); v != "" {
		f.Currency = strings.ToUpper(strings.TrimSpace(v))
	}
	switch q.Get("is_active") {
	case "true":
		t := true
		f.IsActive = &t
	case "false":
		fv := false
		f.IsActive = &fv
	}
	list, err := c.banking().ListBankAccounts(r.Context(), c.schema, c.tenantID, f)
	return http.StatusOK, list, err
}

func createBankAccount(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var req banking.CreateBankAccountRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	a, err := c.banking().CreateBankAccount(r.Context(), c.schema, c.tenantID, c.userID, &req)
	return http.StatusCreated, a, err
}

func getBankAccount(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	a, err := c.banking().GetBankAccount(r.Context(), c.schema, c.tenantID, id)
	return http.StatusOK, a, err
}

func updateBankAccount(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	var req banking.UpdateBankAccountRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	a, err := c.banking().UpdateBankAccount(r.Context(), c.schema, c.tenantID, id, &req)
	return http.StatusOK, a, err
}

func deleteBankAccount(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	err = c.banking().DeleteBankAccount(r.Context(), c.schema, c.tenantID, id)
	return http.StatusNoContent, nil, err
}

// ---- bank transactions ----

func listBankTransactions(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	acctID, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	q := r.URL.Query()
	f := &banking.TransactionFilter{BankAccountID: acctID}
	if v := q.Get("status"); v != "" {
		f.Status = banking.TransactionStatus(strings.ToUpper(v))
	}
	if f.FromDate, err = parseDate("from_date", q.Get("from_date")); err != nil {
		return 0, nil, err
	}
	if f.ToDate, err = parseDate("to_date", q.Get("to_date")); err != nil {
		return 0, nil, err
	}
	list, err := c.banking().ListTransactions(r.Context(), c.schema, c.tenantID, c.userID, f)
	return http.StatusOK, list, err
}

func getBankTransaction(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "transactionID")
	if err != nil {
		return 0, nil, err
	}
	t, err := c.banking().GetTransaction(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, t, err
}

// ---- import ----

func importBankTransactions(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	acctID, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	var req banking.ImportCSVRequest
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" {
		req, err = readStatementUpload(w, r)
	} else {
		err = decodeBody(w, r, &req)
	}
	if err != nil {
		return 0, nil, err
	}
	res, err := c.banking().ImportTransactions(r.Context(), c.schema, c.tenantID, acctID, c.userID, &req)
	return http.StatusOK, res, err
}

func listImportHistory(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	acctID, err := pathUUID(r, "accountID")
	if err != nil {
		return 0, nil, err
	}
	list, err := c.banking().ListImportHistory(r.Context(), c.schema, c.tenantID, acctID)
	return http.StatusOK, list, err
}

// ---- categorize / uncategorize ----

func categorizeBankTransactions(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	var req banking.BulkCategorizeRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	results, _, err := c.banking().Categorize(r.Context(), c.schema, c.tenantID, c.userID, idempotencyKey, req)
	return http.StatusOK, results, err
}

func uncategorizeBankTransactions(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	var req banking.BulkUncategorizeRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	_, err := c.banking().Uncategorize(r.Context(), c.schema, c.tenantID, c.userID, idempotencyKey, req)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, map[string]string{"status": "uncategorized"}, nil
}

// ---- review ----

func reviewBankTransaction(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "transactionID")
	if err != nil {
		return 0, nil, err
	}
	var req banking.UpdateReviewRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	t, err := c.banking().UpdateReview(r.Context(), c.schema, c.tenantID, c.userID, id, &req)
	return http.StatusOK, t, err
}

// readStatementUpload accepts one bounded file and sends its normalized rows through the same
// account, currency, duplicate and transaction checks as a JSON import.
func readStatementUpload(w http.ResponseWriter, r *http.Request) (banking.ImportCSVRequest, error) {
	req := banking.ImportCSVRequest{AllOrNothing: true, SkipDuplicates: true}
	query := r.URL.Query()
	for key, dst := range map[string]*bool{"dry_run": &req.DryRun, "skip_duplicates": &req.SkipDuplicates, "all_or_nothing": &req.AllOrNothing} {
		if query.Has(key) {
			val, err := strconv.ParseBool(query.Get(key))
			if err != nil || len(query[key]) != 1 {
				return req, badRequest("invalid " + key)
			}
			*dst = val
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, statements.MaxSize+64*1024)
	reader, err := r.MultipartReader()
	if err != nil {
		return req, badRequest("invalid multipart upload")
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" || part.FileName() == "" {
		return req, badRequest("one statement file is required")
	}
	req.FileName = part.FileName()
	content, err := io.ReadAll(io.LimitReader(part, statements.MaxSize+1))
	if err != nil || len(content) > statements.MaxSize {
		return req, badRequest("invalid or oversized statement upload")
	}
	if _, err = reader.NextPart(); err != io.EOF {
		return req, badRequest("one statement file is required")
	}
	rows, err := statements.Parse(string(content), query.Get("format"))
	if err != nil || len(rows) == 0 {
		return req, badRequest("statement could not be parsed or contains no transactions")
	}
	req.Transactions = rows
	return req, nil
}
