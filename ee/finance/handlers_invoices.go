package finance

import (
	"net/http"
	"strings"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
)

func (c *call) invoices() *invoicing.Service {
	return invoicing.NewService(c.tx, c.svc, taxcodes.NewServiceWithGORM(c.tx))
}

func listInvoices(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	q := r.URL.Query()
	f := invoicing.InvoiceFilter{
		InvoiceType: invoicing.InvoiceType(strings.ToUpper(q.Get("type"))),
		Status:      invoicing.InvoiceStatus(strings.ToUpper(q.Get("status"))),
		Search:      strings.TrimSpace(q.Get("search")),
	}
	var err error
	for param, dst := range map[string]*string{"matter_id": &f.MatterID, "contact_id": &f.ContactID} {
		if v := q.Get(param); v != "" {
			if *dst, err = parseUUID(param, v); err != nil {
				return 0, nil, err
			}
		}
	}
	if f.FromDate, err = parseDate("from_date", q.Get("from_date")); err != nil {
		return 0, nil, err
	}
	if f.ToDate, err = parseDate("to_date", q.Get("to_date")); err != nil {
		return 0, nil, err
	}
	list, err := c.invoices().List(r.Context(), c.schema, c.tenantID, c.userID, f)
	return http.StatusOK, list, err
}

func getInvoice(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "invoiceID")
	if err != nil {
		return 0, nil, err
	}
	inv, err := c.invoices().Get(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, inv, err
}

// createInvoice takes YYYY-MM-DD dates, shadowing the domain's time fields as the journal does.
func createInvoice(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		invoicing.CreateInvoiceRequest
		IssueDate string `json:"issue_date"`
		DueDate   string `json:"due_date"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.CreateInvoiceRequest
	issue, err := parseDate("issue_date", body.IssueDate)
	if err != nil {
		return 0, nil, err
	}
	due, err := parseDate("due_date", body.DueDate)
	if err != nil {
		return 0, nil, err
	}
	if issue != nil {
		req.IssueDate = *issue
	}
	if due != nil {
		req.DueDate = *due
	}
	if req.MatterID != nil && *req.MatterID != "" {
		if _, err := parseUUID("matter_id", *req.MatterID); err != nil {
			return 0, nil, err
		}
	}
	inv, err := c.invoices().Create(r.Context(), c.schema, c.tenantID, c.userID, &req)
	return http.StatusCreated, inv, err
}

func sendInvoice(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "invoiceID")
	if err != nil {
		return 0, nil, err
	}
	inv, err := c.invoices().Send(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, inv, err
}

func voidInvoice(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "invoiceID")
	if err != nil {
		return 0, nil, err
	}
	inv, err := c.invoices().Void(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, inv, err
}

func applyCredit(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "invoiceID")
	if err != nil {
		return 0, nil, err
	}
	var req invoicing.ApplyCreditRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	apps, err := c.invoices().ApplyCredit(r.Context(), c.schema, c.tenantID, c.userID, id, &req)
	return http.StatusCreated, apps, err
}

func listCreditApplications(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "invoiceID")
	if err != nil {
		return 0, nil, err
	}
	apps, err := c.invoices().ListCreditApplications(r.Context(), c.schema, c.tenantID, c.userID, id, r.URL.Query().Get("include_reversed") == "true")
	return http.StatusOK, apps, err
}

func unapplyCredit(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "applicationID")
	if err != nil {
		return 0, nil, err
	}
	app, err := c.invoices().UnapplyCredit(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, app, err
}
