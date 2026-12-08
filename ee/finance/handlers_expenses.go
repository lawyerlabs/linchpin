package finance

import (
	"net/http"
	"strings"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/expenses"
)

func (c *call) expenses() *expenses.Service {
	return expenses.NewService(c.tx, c.svc)
}

func listExpenses(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	status := expenses.ExpenseStatus(strings.ToUpper(r.URL.Query().Get("status")))
	limit, err := parseLimit(r)
	if err != nil {
		return 0, nil, err
	}
	list, err := c.expenses().List(r.Context(), c.schema, c.tenantID, expenses.Filter{Status: status, Limit: limit})
	return http.StatusOK, list, err
}

func getExpense(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "expenseID")
	if err != nil {
		return 0, nil, err
	}
	e, err := c.expenses().Get(r.Context(), c.schema, c.tenantID, id, false)
	return http.StatusOK, e, err
}

func createExpense(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		expenses.CreateRequest
		ExpenseDate string `json:"expense_date"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.CreateRequest
	date, err := parseDate("expense_date", body.ExpenseDate)
	if err != nil {
		return 0, nil, err
	}
	if date != nil {
		req.ExpenseDate = *date
	}
	e, err := c.expenses().Create(r.Context(), c.schema, c.tenantID, c.userID, &req)
	return http.StatusCreated, e, err
}

func submitExpense(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "expenseID")
	if err != nil {
		return 0, nil, err
	}
	e, err := c.expenses().Submit(r.Context(), c.schema, c.tenantID, id, c.userID)
	return http.StatusOK, e, err
}

func approveExpense(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "expenseID")
	if err != nil {
		return 0, nil, err
	}
	e, err := c.expenses().Approve(r.Context(), c.schema, c.tenantID, id, c.userID)
	return http.StatusOK, e, err
}

func rejectExpense(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "expenseID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	e, err := c.expenses().Reject(r.Context(), c.schema, c.tenantID, id, c.userID, body.Reason)
	return http.StatusOK, e, err
}

func postExpense(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "expenseID")
	if err != nil {
		return 0, nil, err
	}
	e, err := c.expenses().Post(r.Context(), c.schema, c.tenantID, id, c.userID)
	return http.StatusOK, e, err
}
