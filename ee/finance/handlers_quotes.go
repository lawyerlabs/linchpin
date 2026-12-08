package finance

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/quotes"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
)

func (c *call) quoteSvc() *quotes.Service {
	inv := invoicing.NewService(c.tx, c.svc, taxcodes.NewServiceWithGORM(c.tx))
	return quotes.NewService(c.tx, c.svc, inv, taxcodes.NewServiceWithGORM(c.tx))
}

func listQuotes(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	q := r.URL.Query()
	f := quotes.QuoteFilter{
		Status:    quotes.QuoteStatus(strings.ToUpper(q.Get("status"))),
		ContactID: q.Get("contact_id"),
		MatterID:  q.Get("matter_id"),
	}
	list, err := c.quoteSvc().List(r.Context(), c.schema, c.tenantID, c.userID, f)
	return http.StatusOK, list, err
}

func getQuote(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "quoteID")
	if err != nil {
		return 0, nil, err
	}
	q, err := c.quoteSvc().Get(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, q, err
}

func createQuote(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		quotes.CreateQuoteRequest
		QuoteDate  string `json:"quote_date"`
		ValidUntil string `json:"valid_until,omitempty"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.CreateQuoteRequest

	qd, err := parseDate("quote_date", body.QuoteDate)
	if err != nil {
		return 0, nil, err
	}
	if qd != nil {
		req.QuoteDate = *qd
	} else {
		req.QuoteDate = time.Now()
	}

	if body.ValidUntil != "" {
		vu, err := parseDate("valid_until", body.ValidUntil)
		if err != nil {
			return 0, nil, err
		}
		req.ValidUntil = vu
	}

	q, err := c.quoteSvc().Create(r.Context(), c.schema, c.tenantID, c.userID, &req)
	return http.StatusCreated, q, err
}

func updateQuote(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "quoteID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		quotes.UpdateQuoteRequest
		QuoteDate  string `json:"quote_date"`
		ValidUntil string `json:"valid_until,omitempty"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.UpdateQuoteRequest

	qd, err := parseDate("quote_date", body.QuoteDate)
	if err != nil {
		return 0, nil, err
	}
	if qd != nil {
		req.QuoteDate = *qd
	}
	if body.ValidUntil != "" {
		vu, err := parseDate("valid_until", body.ValidUntil)
		if err != nil {
			return 0, nil, err
		}
		req.ValidUntil = vu
	}

	q, err := c.quoteSvc().Update(r.Context(), c.schema, c.tenantID, c.userID, id, &req)
	return http.StatusOK, q, err
}

func sendQuote(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "quoteID")
	if err != nil {
		return 0, nil, err
	}
	q, err := c.quoteSvc().Send(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, q, err
}

func acceptQuote(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "quoteID")
	if err != nil {
		return 0, nil, err
	}
	q, err := c.quoteSvc().Accept(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, q, err
}

func rejectQuote(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "quoteID")
	if err != nil {
		return 0, nil, err
	}
	q, err := c.quoteSvc().Reject(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, q, err
}

func convertQuote(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "quoteID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		IssueDate string `json:"issue_date,omitempty"`
		DueDate   string `json:"due_date,omitempty"`
		Notes     string `json:"notes,omitempty"`
	}
	// The body is optional (absent, empty or chunked-empty); when present it must be valid.
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		return 0, nil, badRequest("Invalid request body")
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if err := decodeBody(w, r, &body); err != nil {
			return 0, nil, err
		}
	}

	req := invoicing.CreateInvoiceRequest{Notes: body.Notes}
	if body.IssueDate != "" {
		d, err := parseDate("issue_date", body.IssueDate)
		if err != nil {
			return 0, nil, err
		}
		if d != nil {
			req.IssueDate = *d
		}
	}
	if body.DueDate != "" {
		d, err := parseDate("due_date", body.DueDate)
		if err != nil {
			return 0, nil, err
		}
		if d != nil {
			req.DueDate = *d
		}
	}

	q, inv, err := c.quoteSvc().ConvertToInvoice(r.Context(), c.schema, c.tenantID, c.userID, id, req)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, map[string]any{"quote": q, "invoice": inv}, nil
}
