package finance

import (
	"net/http"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/payments"
)

func (c *call) payments() *payments.Service {
	return payments.NewService(c.tx, c.svc, c.invoices())
}

func listPayments(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	q := r.URL.Query()
	f := payments.Filter{PaymentType: payments.PaymentType(strings.ToUpper(q.Get("type")))}
	var err error
	for param, dst := range map[string]*string{"contact_id": &f.ContactID, "invoice_id": &f.InvoiceID} {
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
	list, err := c.payments().List(r.Context(), c.schema, c.tenantID, c.userID, f)
	return http.StatusOK, list, err
}

func unallocatedPayments(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	t := payments.PaymentType(strings.ToUpper(r.URL.Query().Get("type")))
	if t == "" {
		t = payments.PaymentTypeReceived
	}
	list, err := c.payments().Unallocated(r.Context(), c.schema, c.tenantID, c.userID, t)
	return http.StatusOK, list, err
}

func getPayment(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "paymentID")
	if err != nil {
		return 0, nil, err
	}
	p, err := c.payments().Get(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, p, err
}

// createPayment takes a YYYY-MM-DD payment_date, shadowing the domain's time field.
func createPayment(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		payments.CreateRequest
		PaymentDate string `json:"payment_date"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.CreateRequest
	date, err := parseDate("payment_date", body.PaymentDate)
	if err != nil {
		return 0, nil, err
	}
	if date != nil {
		req.PaymentDate = *date
	}
	p, err := c.payments().Create(r.Context(), c.schema, c.tenantID, c.userID, &req)
	return http.StatusCreated, p, err
}

func allocatePayment(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "paymentID")
	if err != nil {
		return 0, nil, err
	}
	var req payments.AllocationRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	p, err := c.payments().Allocate(r.Context(), c.schema, c.tenantID, c.userID, id, &req)
	return http.StatusOK, p, err
}

func reversePayment(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "paymentID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		payments.ReverseRequest
		PaymentDate string `json:"payment_date"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.ReverseRequest
	date, err := parseDate("payment_date", body.PaymentDate)
	if err != nil {
		return 0, nil, err
	}
	req.PaymentDate = time.Time{}
	if date != nil {
		req.PaymentDate = *date
	}
	res, err := c.payments().Reverse(r.Context(), c.schema, c.tenantID, c.userID, id, &req)
	return http.StatusCreated, res, err
}
