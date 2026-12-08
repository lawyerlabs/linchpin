package finance

import (
	"net/http"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/recurring"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
)

func (c *call) recurringSvc() *recurring.Service {
	inv := invoicing.NewService(c.tx, c.svc, taxcodes.NewServiceWithGORM(c.tx))
	return recurring.NewService(c.tx, inv, taxcodes.NewServiceWithGORM(c.tx))
}

func listRecurring(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	activeOnly := r.URL.Query().Get("active_only") == "true"
	list, err := c.recurringSvc().List(r.Context(), c.schema, c.tenantID, c.userID, activeOnly)
	return http.StatusOK, list, err
}

func listHeld(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	list, err := c.recurringSvc().ListHeld(r.Context(), c.schema, c.tenantID, c.userID)
	return http.StatusOK, list, err
}

func getRecurring(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "recurringID")
	if err != nil {
		return 0, nil, err
	}
	ri, err := c.recurringSvc().Get(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, ri, err
}

func createRecurring(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		recurring.CreateRecurringInvoiceRequest
		StartDate string  `json:"start_date"`
		EndDate   string  `json:"end_date,omitempty"`
		MatterID  *string `json:"matter_id,omitempty"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.CreateRecurringInvoiceRequest
	start, err := parseDate("start_date", body.StartDate)
	if err != nil {
		return 0, nil, err
	}
	if start == nil {
		return 0, nil, badRequest("start_date is required")
	}
	req.StartDate = *start
	if strings.TrimSpace(body.EndDate) != "" {
		end, err := parseDate("end_date", body.EndDate)
		if err != nil {
			return 0, nil, err
		}
		req.EndDate = end
	}
	req.UserID = c.userID
	if body.MatterID != nil && *body.MatterID != "" {
		req.SetMatterID(body.MatterID)
	}

	ri, err := c.recurringSvc().Create(r.Context(), c.schema, c.tenantID, c.userID, &req)
	return http.StatusCreated, ri, err
}

func updateRecurring(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "recurringID")
	if err != nil {
		return 0, nil, err
	}
	var req recurring.UpdateRecurringInvoiceRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	ri, err := c.recurringSvc().Update(r.Context(), c.schema, c.tenantID, c.userID, id, &req)
	return http.StatusOK, ri, err
}

func deleteRecurring(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "recurringID")
	if err != nil {
		return 0, nil, err
	}
	err = c.recurringSvc().Delete(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusNoContent, nil, err
}

func pauseRecurring(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "recurringID")
	if err != nil {
		return 0, nil, err
	}
	err = c.recurringSvc().Pause(r.Context(), c.schema, c.tenantID, id)
	return http.StatusNoContent, nil, err
}

func resumeRecurring(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "recurringID")
	if err != nil {
		return 0, nil, err
	}
	err = c.recurringSvc().Resume(r.Context(), c.schema, c.tenantID, id)
	return http.StatusNoContent, nil, err
}

func generateRecurring(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "recurringID")
	if err != nil {
		return 0, nil, err
	}
	result, err := c.recurringSvc().Generate(r.Context(), c.schema, c.tenantID, c.userID, id)
	return http.StatusOK, result, err
}

func generateDueRecurring(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	asOf := time.Now()
	results, err := c.recurringSvc().GenerateDue(r.Context(), c.tx, c.schema, c.tenantID, c.userID, asOf)
	return http.StatusOK, results, err
}

func recurringFromInvoice(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	invoiceID, err := pathUUID(r, "invoiceID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		recurring.CreateFromInvoiceRequest
		StartDate string `json:"start_date"`
		EndDate   string `json:"end_date,omitempty"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	req := body.CreateFromInvoiceRequest
	req.InvoiceID = invoiceID
	start, err := parseDate("start_date", body.StartDate)
	if err != nil {
		return 0, nil, err
	}
	if start == nil {
		return 0, nil, badRequest("start_date is required")
	}
	req.StartDate = *start
	if strings.TrimSpace(body.EndDate) != "" {
		end, err := parseDate("end_date", body.EndDate)
		if err != nil {
			return 0, nil, err
		}
		req.EndDate = end
	}
	req.UserID = c.userID

	ri, err := c.recurringSvc().CreateFromInvoice(r.Context(), c.schema, c.tenantID, c.userID, &req)
	return http.StatusCreated, ri, err
}

func verifyRecurringSource(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "recurringID")
	if err != nil {
		return 0, nil, err
	}
	var body struct {
		InvoiceID *string `json:"invoice_id,omitempty"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	err = c.recurringSvc().VerifySource(r.Context(), c.schema, c.tenantID, id, c.userID, body.InvoiceID)
	return http.StatusNoContent, nil, err
}
