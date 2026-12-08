package finance

import (
	"context"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/csvimport"
)

// ---- CSV imports ----
//
// Each import is a multipart POST with exactly one "file" part. ?preview=true validates and
// reports without writing; the default commits. A commit with row errors returns 422 with the
// row list and writes nothing.

// @Summary Preview or import fixed assets from CSV (EE finance)
// @Tags Finance
// @Accept mpfd
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param preview query bool false "Validate without writing"
// @Param file formData file true "CSV file"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string "Malformed CSV or request"
// @Failure 409 {object} map[string]string "Conflicting import key"
// @Failure 422 {object} CSVImportRowsErrorResponse "Invalid CSV row data"
// @Router /tenants/{tenantID}/modules/finance/assets/import [post]
func importAssetsCSV(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	return runCSVImport(c, w, r, csvimport.New(c.tx, c.svc).Assets)
}

// @Summary Preview or import expenses from CSV (EE finance)
// @Tags Finance
// @Accept mpfd
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param preview query bool false "Validate without writing"
// @Param file formData file true "CSV file"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string "Malformed CSV or request"
// @Failure 409 {object} map[string]string "Conflicting import key"
// @Failure 422 {object} CSVImportRowsErrorResponse "Invalid CSV row data"
// @Router /tenants/{tenantID}/modules/finance/expenses/import [post]
func importExpensesCSV(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	return runCSVImport(c, w, r, csvimport.New(c.tx, c.svc).Expenses)
}

// @Summary Preview or import recurring invoice templates from CSV (EE finance)
// @Tags Finance
// @Accept mpfd
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param preview query bool false "Validate without writing"
// @Param file formData file true "CSV file"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string "Malformed CSV or request"
// @Failure 409 {object} map[string]string "Conflicting import key"
// @Failure 422 {object} CSVImportRowsErrorResponse "Invalid CSV row data"
// @Router /tenants/{tenantID}/modules/finance/recurring-invoices/import [post]
func importRecurringCSV(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	return runCSVImport(c, w, r, csvimport.New(c.tx, c.svc).Recurring)
}

type csvImportFn func(ctx context.Context, schema, tenantID, userID string, data []byte, preview bool) (*csvimport.Result, error)

// CSVImportRowsErrorResponse documents csvimport.RowsError, whose imported row type Swag cannot resolve.
type CSVImportRowsErrorResponse struct {
	Errors []CSVImportRowError `json:"errors"`
}

type CSVImportRowError struct {
	Row         int    `json:"row"`
	TemplateKey string `json:"template_key,omitempty"`
	Message     string `json:"message"`
}

func runCSVImport(c *call, w http.ResponseWriter, r *http.Request, fn csvImportFn) (int, any, error) {
	preview, err := parseCSVPreview(r)
	if err != nil {
		return 0, nil, err
	}
	data, err := readCSVUpload(w, r)
	if err != nil {
		return 0, nil, err
	}
	// A RowsError is returned as an error so the host transaction rolls back every earlier row.
	res, err := fn(r.Context(), c.schema, c.tenantID, c.userID, data, preview)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, res, nil
}

func parseCSVPreview(r *http.Request) (bool, error) {
	q := r.URL.Query()
	if !q.Has("preview") {
		return false, nil
	}
	if len(q["preview"]) != 1 {
		return false, badRequest("invalid preview")
	}
	v, err := strconv.ParseBool(q.Get("preview"))
	if err != nil {
		return false, badRequest("invalid preview")
	}
	return v, nil
}

// readCSVUpload returns the bytes of the single "file" part, bounded by csvimport.MaxBytes.
func readCSVUpload(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "multipart/form-data" {
		return nil, badRequest("multipart/form-data upload with one file part is required")
	}
	r.Body = http.MaxBytesReader(w, r.Body, csvimport.MaxBytes+64*1024)
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, badRequest("invalid multipart upload")
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" {
		return nil, badRequest("one CSV file part is required")
	}
	data, err := io.ReadAll(io.LimitReader(part, csvimport.MaxBytes+1))
	if err != nil || len(data) > csvimport.MaxBytes {
		return nil, badRequest("invalid or oversized CSV upload")
	}
	if _, err := reader.NextPart(); err != io.EOF {
		return nil, badRequest("one CSV file part is required")
	}
	return data, nil
}
