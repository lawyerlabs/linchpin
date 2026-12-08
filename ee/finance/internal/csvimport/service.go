// Package csvimport previews and atomically imports assets, expenses and recurring templates
// from CSV. Preview and commit both run the ordinary create services on the caller's single host
// transaction. Preview rolls its writes back; commit keeps them only when every row is valid.
package csvimport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/assets"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/expenses"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/recurring"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
	"github.com/lawyerlabs/linchpin/internal/database"
)

const (
	// MaxBytes bounds one uploaded CSV.
	MaxBytes = 10 << 20
	// MaxRows bounds data lines in one uploaded CSV.
	MaxRows   = 1000
	maxKeyLen = 200
)

// ErrConflict means an import key was used before with different content.
var ErrConflict = errors.New("import key conflicts with different content")

// Entity kinds recorded in finance_import_records.
const (
	kindAsset     = "asset"
	kindExpense   = "expense"
	kindRecurring = "recurring_invoice"
)

// Result is the preview or commit outcome. Row errors never allow a commit to succeed.
type Result struct {
	Preview    bool       `json:"preview"`
	Imported   int        `json:"imported"`
	Duplicates int        `json:"duplicates"`
	Errors     []RowError `json:"errors,omitempty"` // RowError is emitted as csvimport.RowError by Swagger.
}

// RowError identifies a physical CSV line and, for recurring input, its template.
type RowError struct {
	Row         int    `json:"row"`
	TemplateKey string `json:"template_key,omitempty"`
	Message     string `json:"message"`
}

// RowsError is returned by a commit that has row errors. Nothing was written.
type RowsError struct {
	Rows []RowError `json:"errors"`
}

func (e *RowsError) Error() string { return fmt.Sprintf("CSV import has %d invalid rows", len(e.Rows)) }

// Service runs imports on the host transaction db.
type Service struct {
	db       *gorm.DB
	assets   *assets.Service
	expenses *expenses.Service
	recur    *recurring.Service
}

// New binds the importer to the host ledger transaction.
func New(db *gorm.DB, ledger *accounting.Service) *Service {
	tax := taxcodes.NewServiceWithGORM(db)
	return &Service{
		db:       db,
		assets:   assets.NewService(db, ledger),
		expenses: expenses.NewService(db, ledger),
		recur:    recurring.NewService(db, invoicing.NewService(db, ledger, tax), tax),
	}
}

// line is one physical CSV record. n is its 1-based line number in the file.
type line struct {
	n      int
	values map[string]string
}

// rowError marks a validation failure of one row. row is the physical CSV line when the failure
// belongs to a line other than the one being run (0 otherwise). Other errors from the services are
// classified by rowScope: database, context and conflict errors are fatal, the rest are row errors.
type rowError struct {
	row int
	msg string
	err error // cause, kept so isFatal still sees database errors
}

func (e rowError) Error() string { return e.msg }

func (e rowError) Unwrap() error { return e.err }

func invalid(format string, args ...any) error { return rowError{msg: fmt.Sprintf(format, args...)} }

// atLine attaches the physical line number n to err.
func atLine(n int, err error) error { return rowError{row: n, msg: rowMessage(err), err: err} }

// parseCSV checks size and header and returns the data lines. Blank lines and short or long
// lines are errors, so the reported line numbers are exact.
func parseCSV(data []byte) ([]line, error) {
	if len(data) == 0 || len(data) > MaxBytes {
		return nil, fmt.Errorf("%w: CSV size must be between 1 and %d bytes", accounting.ErrInvalidInput, MaxBytes)
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = 0 // every line must match the header width
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%w: read CSV header: %v", accounting.ErrInvalidInput, err)
	}
	keys := make([]string, len(header))
	seen := map[string]bool{}
	for i, h := range header {
		keys[i] = headerKey(h)
		if keys[i] == "" || seen[keys[i]] {
			return nil, fmt.Errorf("%w: CSV headers must be non-empty and unique", accounting.ErrInvalidInput)
		}
		seen[keys[i]] = true
	}
	var out []line
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: read CSV: %v", accounting.ErrInvalidInput, err)
		}
		// encoding/csv skips empty lines, so the physical line number comes from the reader.
		n, _ := r.FieldPos(0)
		if len(out) >= MaxRows {
			return nil, fmt.Errorf("%w: CSV exceeds %d rows", accounting.ErrInvalidInput, MaxRows)
		}
		values := make(map[string]string, len(keys))
		blank := true
		for i, k := range keys {
			v := strings.TrimSpace(rec[i])
			values[k] = v
			if v != "" {
				blank = false
			}
		}
		if blank {
			return nil, fmt.Errorf("%w: CSV line %d is blank", accounting.ErrInvalidInput, n)
		}
		out = append(out, line{n: n, values: values})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: CSV contains no rows", accounting.ErrInvalidInput)
	}
	return out, nil
}

func headerKey(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.NewReplacer("-", "_", " ", "_", "/", "_", ".", "").Replace(v)
	return strings.Trim(v, "_")
}

func (l line) required(name string) (string, error) {
	if v := l.values[name]; v != "" {
		return v, nil
	}
	return "", invalid("%s is required", name)
}

func (l line) optional(name string) string { return l.values[name] }

func (l line) isoDate(name string) (time.Time, error) {
	v, err := l.required(name)
	if err != nil {
		return time.Time{}, err
	}
	d, err := time.Parse("2006-01-02", v)
	if err != nil {
		return time.Time{}, invalid("%s must be an ISO date YYYY-MM-DD", name)
	}
	return d, nil
}

func (l line) exactDecimal(name string) (decimal.Decimal, error) {
	v, err := l.required(name)
	if err != nil {
		return decimal.Zero, err
	}
	d, err := decimal.NewFromString(v)
	if err != nil {
		return decimal.Zero, invalid("%s must be an exact decimal amount", name)
	}
	return d, nil
}

// exactDecimalOr returns the default when the column is blank, and a parse error otherwise.
func (l line) exactDecimalOr(name string, def decimal.Decimal) (decimal.Decimal, error) {
	if l.values[name] == "" {
		return def, nil
	}
	return l.exactDecimal(name)
}

func (l line) positiveInt(name string) (int, error) {
	v, err := l.required(name)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, invalid("%s must be a positive integer", name)
	}
	return n, nil
}

func (l line) importKey() (string, error) {
	k, err := l.required("import_key")
	if err != nil {
		return "", err
	}
	if len(k) > maxKeyLen {
		return "", invalid("import_key must be at most %d characters", maxKeyLen)
	}
	for _, r := range k {
		if r < 0x20 || r == 0x7f {
			return "", invalid("import_key must not contain control characters")
		}
	}
	return k, nil
}

func optionalPtr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// contentHash hashes the canonical JSON of the rows: each row is a list of sorted [column, value]
// pairs, and rows keep file order. JSON escaping keeps distinct rows from colliding.
func contentHash(rows ...map[string]string) string {
	out := make([][][2]string, 0, len(rows))
	for _, values := range rows {
		keys := make([]string, 0, len(values))
		for k := range values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		pairs := make([][2]string, 0, len(keys))
		for _, k := range keys {
			pairs = append(pairs, [2]string{k, values[k]})
		}
		out = append(out, pairs)
	}
	raw, _ := json.Marshal(out) // only strings: cannot fail
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// validKeys returns the distinct valid import keys of lines. Invalid keys are reported per row by
// the row import, so they are skipped here.
func validKeys(lines []line) []string {
	seen := map[string]bool{}
	var keys []string
	for _, l := range lines {
		if k, err := l.importKey(); err == nil && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	return keys
}

// lockKeys takes the advisory lock of every distinct key of one batch, in ascending lock-id order,
// before any row is written. Concurrent batches that share keys then acquire them in the same order
// and cannot deadlock. Locks are held until the transaction ends, so a replay waits for the first
// commit and then sees its record.
func (s *Service) lockKeys(ctx context.Context, tenantID, kind string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	db := s.db.WithContext(ctx)
	ids := make([]int64, 0, len(keys))
	for _, k := range keys {
		var id int64
		if err := db.Raw("SELECT hashtextextended(?, 0)", "csvimport|"+tenantID+"|"+kind+"|"+k).Scan(&id).Error; err != nil {
			return err
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for i, id := range ids {
		if i > 0 && ids[i-1] == id {
			continue
		}
		if err := db.Exec("SELECT pg_advisory_xact_lock(?)", id).Error; err != nil {
			return err
		}
	}
	return nil
}

type record struct {
	TenantID    string    `gorm:"column:tenant_id"`
	EntityType  string    `gorm:"column:entity_type"`
	ImportKey   string    `gorm:"column:import_key"`
	ContentHash string    `gorm:"column:content_hash"`
	EntityID    string    `gorm:"column:entity_id"`
	CreatedAt   time.Time `gorm:"column:created_at"`
}

func (s *Service) records(ctx context.Context, schema string) (*gorm.DB, error) {
	t, err := database.TenantTable(s.db, schema, "finance_import_records")
	if err != nil {
		return nil, err
	}
	return t.WithContext(ctx), nil
}

// replayed checks whether this key was imported already. The caller holds the batch's key locks
// (lockKeys). It returns true for an identical replay and ErrConflict for the same key with
// different content.
func (s *Service) replayed(ctx context.Context, schema, tenantID, kind, key, hash string) (bool, error) {
	t, err := s.records(ctx, schema)
	if err != nil {
		return false, err
	}
	var r record
	err = t.Where("tenant_id = ? AND entity_type = ? AND import_key = ?", tenantID, kind, key).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if r.ContentHash != hash {
		return false, ErrConflict
	}
	return true, nil
}

func (s *Service) remember(ctx context.Context, schema, tenantID, userID, kind, key, hash, entityID string) error {
	t, err := s.records(ctx, schema)
	if err != nil {
		return err
	}
	return t.Create(&record{
		TenantID: tenantID, EntityType: kind, ImportKey: key, ContentHash: hash,
		EntityID: entityID, CreatedAt: time.Now(),
	}).Error
}

// Assets imports fixed assets.
func (s *Service) Assets(ctx context.Context, schema, tenantID, userID string, data []byte, preview bool) (*Result, error) {
	lines, err := parseCSV(data)
	if err != nil {
		return nil, err
	}
	return s.run(ctx, preview, func(res *Result) error {
		if err := s.lockKeys(ctx, tenantID, kindAsset, validKeys(lines)); err != nil {
			return err
		}
		for _, l := range lines {
			if err := s.rowScope(ctx, l, "", res, func() error {
				return s.importAsset(ctx, schema, tenantID, userID, l, res)
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) importAsset(ctx context.Context, schema, tenantID, userID string, l line, res *Result) error {
	key, err := l.importKey()
	if err != nil {
		return err
	}
	name, err := l.required("name")
	if err != nil {
		return err
	}
	date, err := l.isoDate("purchase_date")
	if err != nil {
		return err
	}
	cost, err := l.exactDecimal("purchase_cost")
	if err != nil {
		return err
	}
	life, err := l.positiveInt("useful_life_months")
	if err != nil {
		return err
	}
	residual, err := l.exactDecimalOr("residual_value", decimal.Zero)
	if err != nil {
		return err
	}
	hash := contentHash(l.values)
	dup, err := s.replayed(ctx, schema, tenantID, kindAsset, key, hash)
	if err != nil {
		return err
	}
	if dup {
		res.Duplicates++
		return nil
	}
	a, err := s.assets.CreateAsset(ctx, schema, tenantID, &assets.CreateAssetRequest{
		Name:             name,
		Description:      l.optional("description"),
		CategoryID:       optionalPtr(l.optional("category_id")),
		PurchaseDate:     date,
		PurchaseCost:     cost,
		SupplierID:       optionalPtr(l.optional("supplier_id")),
		UsefulLifeMonths: life,
		ResidualValue:    residual,
		UserID:           userID,
	})
	if err != nil {
		return err
	}
	if err := s.remember(ctx, schema, tenantID, userID, kindAsset, key, hash, a.ID); err != nil {
		return err
	}
	res.Imported++
	return nil
}

// Expenses imports draft expenses.
func (s *Service) Expenses(ctx context.Context, schema, tenantID, userID string, data []byte, preview bool) (*Result, error) {
	lines, err := parseCSV(data)
	if err != nil {
		return nil, err
	}
	return s.run(ctx, preview, func(res *Result) error {
		if err := s.lockKeys(ctx, tenantID, kindExpense, validKeys(lines)); err != nil {
			return err
		}
		for _, l := range lines {
			if err := s.rowScope(ctx, l, "", res, func() error {
				return s.importExpense(ctx, schema, tenantID, userID, l, res)
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) importExpense(ctx context.Context, schema, tenantID, userID string, l line, res *Result) error {
	key, err := l.importKey()
	if err != nil {
		return err
	}
	merchant, err := l.required("merchant")
	if err != nil {
		return err
	}
	date, err := l.isoDate("expense_date")
	if err != nil {
		return err
	}
	amount, err := l.exactDecimal("amount")
	if err != nil {
		return err
	}
	exp, err := l.required("expense_account_id")
	if err != nil {
		return err
	}
	pay, err := l.required("payment_account_id")
	if err != nil {
		return err
	}
	rate, err := l.exactDecimalOr("exchange_rate", decimal.Zero)
	if err != nil {
		return err
	}
	hash := contentHash(l.values)
	dup, err := s.replayed(ctx, schema, tenantID, kindExpense, key, hash)
	if err != nil {
		return err
	}
	if dup {
		res.Duplicates++
		return nil
	}
	e, err := s.expenses.Create(ctx, schema, tenantID, userID, &expenses.CreateRequest{
		ExpenseDate:      date,
		Merchant:         merchant,
		Description:      l.optional("description"),
		ContactID:        optionalPtr(l.optional("contact_id")),
		ExpenseAccountID: exp,
		PaymentAccountID: pay,
		Amount:           amount,
		Currency:         l.optional("currency"),
		ExchangeRate:     rate,
	})
	if err != nil {
		return err
	}
	if err := s.remember(ctx, schema, tenantID, userID, kindExpense, key, hash, e.ID); err != nil {
		return err
	}
	res.Imported++
	return nil
}

// Recurring imports recurring invoice templates. Rows with the same import_key form one template;
// its template fields must agree on every row. A bad row or template is reported with its line
// number and template key, and aborts the whole commit.
func (s *Service) Recurring(ctx context.Context, schema, tenantID, userID string, data []byte, preview bool) (*Result, error) {
	lines, err := parseCSV(data)
	if err != nil {
		return nil, err
	}
	groups, order, bad := groupTemplates(lines)
	return s.run(ctx, preview, func(res *Result) error {
		if err := s.lockKeys(ctx, tenantID, kindRecurring, order); err != nil {
			return err
		}
		res.Errors = append(res.Errors, bad...)
		for _, key := range order {
			g := groups[key]
			if err := s.rowScope(ctx, g.lines[0], key, res, func() error {
				return s.importTemplate(ctx, schema, tenantID, userID, key, g, res)
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// templateGroup is the rows of one template. Its first line carries the template fields. Errors
// on a line are reported with that line's number.
type templateGroup struct {
	lines []line
	err   map[int]error // per line number: first validation error on that line
}

// groupTemplates groups lines by their validated import key, in file order. A line whose key is
// invalid is a row error and joins no group, so no blank template is created.
func groupTemplates(lines []line) (map[string]*templateGroup, []string, []RowError) {
	groups := map[string]*templateGroup{}
	var order []string
	var bad []RowError
	for _, l := range lines {
		key, err := l.importKey()
		if err != nil {
			bad = append(bad, RowError{Row: l.n, Message: rowMessage(err)})
			continue
		}
		g, ok := groups[key]
		if !ok {
			g = &templateGroup{err: map[int]error{}}
			groups[key] = g
			order = append(order, key)
		}
		g.lines = append(g.lines, l)
	}
	return groups, order, bad
}

// templateFields are the columns that must match on every row of one template.
var templateFields = []string{"name", "contact_id", "matter_id", "invoice_type", "currency", "exchange_rate", "frequency",
	"start_date", "end_date", "payment_terms_days", "reference", "notes"}

func (s *Service) importTemplate(ctx context.Context, schema, tenantID, userID, key string, g *templateGroup, res *Result) error {
	first := g.lines[0]
	for _, l := range g.lines[1:] {
		for _, f := range templateFields {
			if l.values[f] != first.values[f] {
				return atLine(l.n, invalid("%s differs from line %d for template %q", f, first.n, key))
			}
		}
	}
	req, err := recurringRequest(first, g.lines)
	if err != nil {
		return err
	}
	hash := contentHash(valuesOf(g.lines)...)
	dup, err := s.replayed(ctx, schema, tenantID, kindRecurring, key, hash)
	if err != nil {
		return err
	}
	if dup {
		res.Duplicates++
		return nil
	}
	t, err := s.recur.Create(ctx, schema, tenantID, userID, req)
	if err != nil {
		// req.Lines is built from g.lines in order, so a 1-based line index maps to its CSV row.
		var le *recurring.LineError
		if errors.As(err, &le) && le.Line >= 1 && le.Line <= len(g.lines) {
			return atLine(g.lines[le.Line-1].n, le.Err)
		}
		return err
	}
	if err := s.remember(ctx, schema, tenantID, userID, kindRecurring, key, hash, t.ID); err != nil {
		return err
	}
	res.Imported++
	return nil
}

func valuesOf(lines []line) []map[string]string {
	out := make([]map[string]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.values)
	}
	return out
}

// recurringRequest builds the create request from the template fields of first and the line
// fields of every row. A bad line reports its own line number.
func recurringRequest(first line, lines []line) (*recurring.CreateRecurringInvoiceRequest, error) {
	name, err := first.required("name")
	if err != nil {
		return nil, err
	}
	contact, err := first.required("contact_id")
	if err != nil {
		return nil, err
	}
	freq, err := first.required("frequency")
	if err != nil {
		return nil, err
	}
	start, err := first.isoDate("start_date")
	if err != nil {
		return nil, err
	}
	req := &recurring.CreateRecurringInvoiceRequest{
		Name:        name,
		ContactID:   contact,
		InvoiceType: first.optional("invoice_type"),
		Currency:    first.optional("currency"),
		Frequency:   recurring.Frequency(strings.ToUpper(freq)),
		StartDate:   start,
		Reference:   first.optional("reference"),
		Notes:       first.optional("notes"),
	}
	if matterID := optionalPtr(first.optional("matter_id")); matterID != nil {
		req.SetMatterID(matterID)
	}
	if v := first.optional("exchange_rate"); v != "" {
		if req.ExchangeRate, err = first.exactDecimal("exchange_rate"); err != nil {
			return nil, err
		}
	}
	if v := first.optional("end_date"); v != "" {
		end, err := first.isoDate("end_date")
		if err != nil {
			return nil, err
		}
		req.EndDate = &end
	}
	if v := first.optional("payment_terms_days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return nil, invalid("payment_terms_days must be a non-negative integer")
		}
		req.PaymentTermsDays = n
	}
	for _, l := range lines {
		ln, err := recurringLine(l)
		if err != nil {
			return nil, atLine(l.n, err)
		}
		req.Lines = append(req.Lines, ln)
	}
	return req, nil
}

func recurringLine(l line) (recurring.CreateRecurringInvoiceLineRequest, error) {
	desc, err := l.required("line_description")
	if err != nil {
		return recurring.CreateRecurringInvoiceLineRequest{}, err
	}
	qty, err := l.exactDecimal("quantity")
	if err != nil {
		return recurring.CreateRecurringInvoiceLineRequest{}, err
	}
	price, err := l.exactDecimal("unit_price")
	if err != nil {
		return recurring.CreateRecurringInvoiceLineRequest{}, err
	}
	discount, err := l.exactDecimalOr("discount_percent", decimal.Zero)
	if err != nil {
		return recurring.CreateRecurringInvoiceLineRequest{}, err
	}
	rate, err := l.exactDecimalOr("tax_rate", decimal.Zero)
	if err != nil {
		return recurring.CreateRecurringInvoiceLineRequest{}, err
	}
	treatment, err := invoicing.NormalizeTaxTreatment(l.optional("tax_treatment"))
	if err != nil {
		return recurring.CreateRecurringInvoiceLineRequest{}, invalid("tax_treatment is not supported")
	}
	return recurring.CreateRecurringInvoiceLineRequest{
		Description:     desc,
		Quantity:        qty,
		Unit:            l.optional("unit"),
		UnitPrice:       price,
		DiscountPercent: discount,
		TaxRate:         rate,
		TaxTreatment:    treatment,
		AccountID:       optionalPtr(l.optional("account_id")),
		TaxCodeID:       optionalPtr(l.optional("tax_code_id")),
		TaxCode:         l.optional("tax_code"),
	}, nil
}

// rowScope runs one row (or one template) under a savepoint. A row error is recorded and its partial
// writes are rolled back, then the import continues. A database or context error is fatal and the
// host transaction rolls back.
func (s *Service) rowScope(ctx context.Context, l line, template string, res *Result, fn func() error) error {
	db := s.db.WithContext(ctx)
	if err := db.Exec("SAVEPOINT csv_row").Error; err != nil {
		return err
	}
	err := fn()
	if err == nil {
		return db.Exec("RELEASE SAVEPOINT csv_row").Error
	}
	if isFatal(ctx, err) {
		return err
	}
	if rbErr := db.Exec("ROLLBACK TO SAVEPOINT csv_row").Error; rbErr != nil {
		return rbErr
	}
	if rel := db.Exec("RELEASE SAVEPOINT csv_row").Error; rel != nil {
		return rel
	}
	row := l.n
	var scoped rowError
	if errors.As(err, &scoped) && scoped.row != 0 {
		row = scoped.row
	}
	res.Errors = append(res.Errors, RowError{Row: row, TemplateKey: template, Message: rowMessage(err)})
	return nil
}

// isFatal reports errors that must abort the whole import. Data problems in a row (SQLSTATE class
// 22 data exception, class 23 integrity constraint) stay row errors; other database errors and
// context cancellation do not.
func isFatal(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, gorm.ErrInvalidTransaction) || errors.Is(err, ErrConflict) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return !strings.HasPrefix(pgErr.Code, "22") && !strings.HasPrefix(pgErr.Code, "23")
	}
	return false
}

// rowMessage shows a validation message as is. A database data or integrity error gets a generic
// message, because the driver text exposes constraint and column names. Other service errors are
// shown with their text, which the services already write for clients.
func rowMessage(err error) string {
	var rowErr rowError
	if errors.As(err, &rowErr) {
		return rowErr.msg
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23")) {
		return "a value in this row was rejected by the database"
	}
	return err.Error()
}

// run executes body on the host transaction. Preview rolls its writes back to a savepoint; commit
// returns a RowsError when any row failed, so the host rolls back the whole request.
func (s *Service) run(ctx context.Context, preview bool, body func(*Result) error) (*Result, error) {
	res := &Result{Preview: preview}
	db := s.db.WithContext(ctx)
	if preview {
		if err := db.Exec("SAVEPOINT csv_preview").Error; err != nil {
			return nil, err
		}
		err := body(res)
		if rbErr := db.Exec("ROLLBACK TO SAVEPOINT csv_preview").Error; rbErr != nil {
			return nil, rbErr
		}
		if relErr := db.Exec("RELEASE SAVEPOINT csv_preview").Error; relErr != nil {
			return nil, relErr
		}
		if err != nil {
			return nil, err
		}
		return res, nil
	}
	if err := body(res); err != nil {
		return nil, err
	}
	if len(res.Errors) > 0 {
		return nil, &RowsError{Rows: res.Errors}
	}
	return res, nil
}
