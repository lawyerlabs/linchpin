package finance

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/assets"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/banking"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/csvimport"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/expenses"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/hst"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/payments"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/quotes"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/recurring"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

const maxBodyBytes = 1 << 20

// call is one request's view of the ledger, bound to the transaction and workspace.
type call struct {
	tx       *gorm.DB // the host ledger transaction; other finance services build on it
	svc      *accounting.Service
	schema   string
	tenantID string
	userID   string
}

// handlerFunc returns the status and body to write after the transaction commits. An error
// rolls the transaction back and is mapped by mapError.
type handlerFunc func(c *call, w http.ResponseWriter, r *http.Request) (int, any, error)

// ledger runs fn inside the host's ledger transaction: read-only for GET, read-write otherwise.
func ledger(fn handlerFunc) func(moduleapi.Services) http.HandlerFunc {
	return func(s moduleapi.Services) http.HandlerFunc {
		ls, ok := s.(Services)
		return func(w http.ResponseWriter, r *http.Request) {
			if !ok {
				writeError(w, http.StatusServiceUnavailable, "The finance module is unavailable")
				return
			}
			claims, ok := auth.GetClaims(r.Context())
			if !ok || claims.TenantID == "" || claims.UserID == "" {
				writeError(w, http.StatusUnauthorized, "Authentication required")
				return
			}
			run := ls.ReadLedger
			if r.Method != http.MethodGet {
				run = ls.WriteLedger
			}
			var status int
			var body any
			err := run(r.Context(), func(tx *gorm.DB, schema string) error {
				c := &call{
					tx:       tx,
					svc:      accounting.NewServiceWithRepository(accounting.NewGORMRepository(tx)),
					schema:   schema,
					tenantID: claims.TenantID,
					userID:   claims.UserID,
				}
				var err error
				status, body, err = fn(c, w, r)
				return err
			})
			if err != nil {
				var rowsErr *csvimport.RowsError
				if errors.As(err, &rowsErr) {
					writeJSON(w, http.StatusUnprocessableEntity, rowsErr)
					return
				}
				code, msg := mapError(err)
				writeError(w, code, msg)
				return
			}
			if file, ok := body.(reportFile); ok {
				file.write(w)
				return
			}
			writeJSON(w, status, body)
		}
	}
}

// badRequest is a handler-level validation failure. It carries a message safe to show.
type badRequest string

func (e badRequest) Error() string { return string(e) }

// mapError turns domain and infrastructure errors into client-safe responses. Unknown errors
// become a generic 500 and never echo the database message.
func mapError(err error) (int, string) {
	var bad badRequest
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &bad):
		return http.StatusBadRequest, string(bad)
	case errors.Is(err, ErrGroupAccess):
		// One answer for missing, revoked and unowned firms: a refusal names no firm.
		return http.StatusForbidden, "Reporting group unavailable"
	case errors.Is(err, ErrGroupInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, gorm.ErrRecordNotFound):
		return http.StatusNotFound, "Record not found"
	case errors.Is(err, accounting.ErrInvalidInput):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, accounting.ErrUnsupportedEvidenceEntity):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, accounting.ErrDocumentNotFound):
		return http.StatusNotFound, "Document not found"
	case errors.Is(err, accounting.ErrPermissionDenied):
		return http.StatusForbidden, "Permission denied"
	case errors.Is(err, accounting.ErrPeriodLocked):
		return http.StatusConflict, "Accounting period is closed"
	case errors.Is(err, accounting.ErrEvidenceNotApproved):
		return http.StatusConflict, "Journal evidence is not an approved supporting document"
	case errors.Is(err, accounting.ErrSystemAccountImmutable):
		return http.StatusConflict, "System accounts cannot be modified"
	case errors.Is(err, accounting.ErrTemplateEvidenceAutoPost):
		return http.StatusConflict, "Template entry requires evidence and cannot be auto-posted"
	case errors.Is(err, accounting.ErrStateConflict), errors.Is(err, accounting.ErrConcurrencyConflict):
		return http.StatusConflict, "The record was changed by another request or is in a state that forbids this action"
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return http.StatusConflict, "A record with the same unique value already exists"
	case errors.Is(err, recurring.ErrNotFound):
		return http.StatusNotFound, "Recurring invoice not found"
	case errors.Is(err, recurring.ErrInactive):
		return http.StatusConflict, err.Error()
	case errors.Is(err, recurring.ErrInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, recurring.ErrSourceManager):
		return http.StatusForbidden, "An active tenant owner or admin is required"
	case errors.Is(err, contacts.ErrMatterNotFound):
		// Same answer for invisible and read-only matters, so restricted matters are not revealed.
		return http.StatusNotFound, "Record not found"
	case errors.Is(err, accounting.ErrReportSize):
		return http.StatusRequestEntityTooLarge, err.Error()
	case errors.Is(err, accounting.ErrReportAccess):
		return http.StatusForbidden, "Report unavailable for your access level"
	case errors.Is(err, taxcodes.ErrNotFound):
		return http.StatusNotFound, "Tax code not found"
	case errors.Is(err, taxcodes.ErrRateChanged):
		return http.StatusConflict, taxcodes.ErrRateChanged.Error()
	case errors.Is(err, taxcodes.ErrInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, invoicing.ErrNotFound):
		return http.StatusNotFound, "Invoice not found"
	case errors.Is(err, invoicing.ErrInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, invoicing.ErrStateConflict):
		return http.StatusConflict, err.Error()
	case errors.Is(err, invoicing.ErrCreditConflict), errors.Is(err, invoicing.ErrCreditRequestReuse):
		return http.StatusConflict, err.Error()
	case errors.Is(err, payments.ErrNotFound):
		return http.StatusNotFound, "Payment not found"
	case errors.Is(err, payments.ErrInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, payments.ErrStateConflict), errors.Is(err, payments.ErrRequestReuse):
		return http.StatusConflict, err.Error()
	case errors.Is(err, banking.ErrNotFound):
		return http.StatusNotFound, "Bank record not found"
	case errors.Is(err, banking.ErrBankMatchRuleNotFound):
		return http.StatusNotFound, "Bank match rule not found"
	case errors.Is(err, banking.ErrReconciliationNotFound):
		return http.StatusNotFound, "Reconciliation not found"
	case errors.Is(err, banking.ErrReconciliationAlreadyDone):
		return http.StatusConflict, banking.ErrReconciliationAlreadyDone.Error()
	case errors.Is(err, banking.ErrApprovedEvidenceRequired):
		return http.StatusConflict, err.Error()
	case errors.Is(err, banking.ErrTransferSameTransaction),
		errors.Is(err, banking.ErrTransferAmountsNotEqual),
		errors.Is(err, banking.ErrTransferCurrencyMismatch),
		errors.Is(err, banking.ErrTransferSameAccount),
		errors.Is(err, banking.ErrTransferDuplicateLink):
		return http.StatusConflict, err.Error()
	case errors.Is(err, banking.ErrInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, banking.ErrStateConflict):
		return http.StatusConflict, err.Error()
	case errors.Is(err, banking.ErrIdempotencyConflict):
		return http.StatusConflict, "Idempotency key was already used with a different request payload"
	case errors.Is(err, quotes.ErrNotFound):
		return http.StatusNotFound, "Quote not found"
	case errors.Is(err, quotes.ErrInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, quotes.ErrStateConflict), errors.Is(err, quotes.ErrAlreadyConverted), errors.Is(err, quotes.ErrNotAccepted):
		return http.StatusConflict, err.Error()
	case errors.Is(err, hst.ErrNotFound):
		return http.StatusNotFound, "HST workpaper not found"
	case errors.Is(err, hst.ErrInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, hst.ErrConflict):
		return http.StatusConflict, err.Error()
	case errors.Is(err, csvimport.ErrConflict):
		return http.StatusConflict, err.Error()
	case errors.Is(err, assets.ErrNotFound):
		return http.StatusNotFound, "Asset not found"
	case errors.Is(err, assets.ErrInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, assets.ErrStateConflict):
		return http.StatusConflict, err.Error()
	case errors.Is(err, assets.ErrAccountingInvalid):
	// --- expenses ---
	case errors.Is(err, expenses.ErrNotFound):
		return http.StatusNotFound, "Expense not found"
	case errors.Is(err, expenses.ErrInvalidStatusTransition):
		return http.StatusConflict, err.Error()
	case errors.Is(err, expenses.ErrAccountingInvalid):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, tenant.ErrUserNotInTenant), errors.Is(err, tenant.ErrTenantNotFound):
		return http.StatusForbidden, "Finance access denied"
	}
	slog.Error("finance request failed", "error", err)
	return http.StatusInternalServerError, "Internal server error"
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return badRequest("Invalid request body")
	}
	// A second JSON value after the first is malformed, even when it is valid JSON.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return badRequest("Invalid request body")
	}
	return nil
}

// parseDate accepts the UI's YYYY-MM-DD dates. Empty means not supplied; any other value must parse.
func parseDate(field, raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	d, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return nil, badRequest(field + " must be a date in YYYY-MM-DD format")
	}
	return &d, nil
}

func parseUUID(field, value string) (string, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return "", badRequest(field + " must be a valid UUID")
	}
	return id.String(), nil
}

func parseAsOfDate(r *http.Request) (time.Time, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("as_of_date"))
	if raw == "" {
		return time.Now(), nil
	}
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, badRequest("Invalid date format. Use YYYY-MM-DD")
	}
	return parsed, nil
}

func parseLimit(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return 50, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 200 {
		return 0, badRequest("Limit must be between 1 and 200")
	}
	return n, nil
}

func activeOnly(r *http.Request) bool {
	return r.URL.Query().Get("active_only") == "true"
}

func pathUUID(r *http.Request, param string) (string, error) {
	return parseUUID(param, chi.URLParam(r, param))
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	if status == 0 {
		return // response already written by the handler
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
