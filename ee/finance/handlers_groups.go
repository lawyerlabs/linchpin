package finance

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// groupHandlerFunc handles a reporting group request. Group authority lives in the host
// (ADR-014): handlers reach other firms only through Services.
type groupHandlerFunc func(s Services, userID string, w http.ResponseWriter, r *http.Request) (int, any, error)

// group adapts a group handler. Unlike ledger, it opens no transaction on the URL's firm.
func group(fn groupHandlerFunc) func(moduleapi.Services) http.HandlerFunc {
	return func(s moduleapi.Services) http.HandlerFunc {
		ls, ok := s.(Services)
		return func(w http.ResponseWriter, r *http.Request) {
			if !ok {
				writeError(w, http.StatusServiceUnavailable, "The finance module is unavailable")
				return
			}
			claims, ok := auth.GetClaims(r.Context())
			if !ok || claims.UserID == "" {
				writeError(w, http.StatusUnauthorized, "Authentication required")
				return
			}
			status, body, err := fn(ls, claims.UserID, w, r)
			if err != nil {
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

func listGroups(s Services, _ string, _ http.ResponseWriter, r *http.Request) (int, any, error) {
	groups, err := s.ListGroups(r.Context())
	return http.StatusOK, groups, err
}

func createGroup(s Services, _ string, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var in GroupInput
	if err := decodeBody(w, r, &in); err != nil {
		return 0, nil, err
	}
	g, err := s.CreateGroup(r.Context(), in)
	return http.StatusCreated, g, err
}

func getGroup(s Services, _ string, _ http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := groupID(r)
	if err != nil {
		return 0, nil, err
	}
	g, err := s.GetGroup(r.Context(), id)
	return http.StatusOK, g, err
}

func updateGroup(s Services, _ string, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := groupID(r)
	if err != nil {
		return 0, nil, err
	}
	var in GroupChange
	if err := decodeBody(w, r, &in); err != nil {
		return 0, nil, err
	}
	g, err := s.UpdateGroup(r.Context(), id, in)
	return http.StatusOK, g, err
}

func deleteGroup(s Services, _ string, _ http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := groupID(r)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusNoContent, nil, s.DeleteGroup(r.Context(), id)
}

func getGroupConsolidation(s Services, _ string, _ http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := groupID(r)
	if err != nil {
		return 0, nil, err
	}
	var out GroupConsolidationConfig
	err = s.ReadGroup(r.Context(), id, func(tx *gorm.DB, _ []GroupFirm) error {
		var e error
		out, e = getGroupConsolidationConfig(tx, id)
		return e
	})
	return http.StatusOK, out, err
}
func putGroupConsolidation(s Services, _ string, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := groupID(r)
	if err != nil {
		return 0, nil, err
	}
	var in GroupConsolidationConfig
	if err = decodeBody(w, r, &in); err != nil {
		return 0, nil, err
	}
	err = s.WriteGroup(r.Context(), id, func(tx *gorm.DB, f []GroupFirm) error { return putGroupConsolidationConfig(r.Context(), tx, id, f, in) })
	return http.StatusNoContent, nil, err
}

// groupID treats a malformed ID like a missing group, so the answer is the same 403.
func groupID(r *http.Request) (string, error) {
	id, err := pathUUID(r, "groupID")
	if err != nil {
		return "", ErrGroupAccess
	}
	return id, nil
}

// GroupBasisCombined labels the group trial balance: firms' balances added by account code, with
// no eliminations or currency translation. It is not a consolidation (#77).
const GroupBasisCombined = "combined"

// GroupTrialBalance is each member firm's own trial balance at one cutoff and snapshot, plus a
// per-account-code combination.
type GroupTrialBalance struct {
	GroupID  string                  `json:"group_id"`
	Basis    string                  `json:"basis"`
	Label    string                  `json:"label"`
	AsOfDate string                  `json:"as_of_date"`
	Firms    []GroupFirmTrialBalance `json:"firms"`
	// Combined is null when the firms' base currencies differ; adding them needs translation (#77).
	Combined *CombinedTrialBalance `json:"combined"`
}

type GroupFirmTrialBalance struct {
	TenantID     string                   `json:"tenant_id"`
	BaseCurrency string                   `json:"base_currency"`
	TrialBalance *accounting.TrialBalance `json:"trial_balance"`
}

type CombinedTrialBalance struct {
	Currency     string            `json:"currency"`
	Accounts     []CombinedAccount `json:"accounts"`
	TotalDebits  decimal.Decimal   `json:"total_debits"`
	TotalCredits decimal.Decimal   `json:"total_credits"`
}

// CombinedAccount sums one account code and type across firms.
type CombinedAccount struct {
	AccountCode   string                 `json:"account_code"`
	AccountType   accounting.AccountType `json:"account_type"`
	DebitBalance  decimal.Decimal        `json:"debit_balance"`
	CreditBalance decimal.Decimal        `json:"credit_balance"`
}

// groupTrialBalance runs the per-firm trial balance against every member firm's schema with the
// caller as actor, in one snapshot. A hidden entry in any firm refuses the whole report.
//
//	GET /groups/{groupID}/reports/trial-balance?as_of_date=YYYY-MM-DD
func groupTrialBalance(s Services, userID string, _ http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := groupID(r)
	if err != nil {
		return 0, nil, err
	}
	asOf, err := parseAsOfDate(r)
	if err != nil {
		return 0, nil, err
	}
	out := GroupTrialBalance{GroupID: id, Basis: GroupBasisCombined, Label: "Combined trial balance (not consolidated)", AsOfDate: asOf.Format(time.DateOnly)}
	err = s.ReadGroup(r.Context(), id, func(tx *gorm.DB, firms []GroupFirm) error {
		var err error
		out.Firms, out.Combined, err = combineTrialBalances(r.Context(), tx, firms, userID, asOf)
		return err
	})
	if err != nil {
		return 0, nil, err
	}
	if err := s.AuditGroupReport(r.Context(), id, "trial-balance", out.AsOfDate, "json"); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, out, nil
}

func combineTrialBalances(ctx context.Context, tx *gorm.DB, firms []GroupFirm, userID string, asOf time.Time) ([]GroupFirmTrialBalance, *CombinedTrialBalance, error) {
	svc := accounting.NewServiceWithRepository(accounting.NewGORMRepository(tx))
	perFirm := make([]GroupFirmTrialBalance, 0, len(firms))
	sameCurrency := true
	type key struct {
		code string
		typ  accounting.AccountType
	}
	sums := map[key]*CombinedAccount{}
	var order []key
	for _, f := range firms {
		tb, err := svc.GetTrialBalance(ctx, f.Schema, f.TenantID, userID, asOf)
		if err != nil {
			return nil, nil, err
		}
		perFirm = append(perFirm, GroupFirmTrialBalance{TenantID: f.TenantID, BaseCurrency: f.BaseCurrency, TrialBalance: tb})
		sameCurrency = sameCurrency && f.BaseCurrency == firms[0].BaseCurrency
		for _, a := range tb.Accounts {
			k := key{a.AccountCode, a.AccountType}
			c, ok := sums[k]
			if !ok {
				c = &CombinedAccount{AccountCode: a.AccountCode, AccountType: a.AccountType}
				sums[k] = c
				order = append(order, k)
			}
			c.DebitBalance = c.DebitBalance.Add(a.DebitBalance)
			c.CreditBalance = c.CreditBalance.Add(a.CreditBalance)
		}
	}
	if !sameCurrency || len(firms) == 0 {
		return perFirm, nil, nil
	}
	combined := &CombinedTrialBalance{Currency: firms[0].BaseCurrency, Accounts: []CombinedAccount{}}
	slices.SortFunc(order, func(a, b key) int { return cmp.Or(cmp.Compare(a.code, b.code), cmp.Compare(a.typ, b.typ)) })
	for _, k := range order {
		c := sums[k]
		// Net each code to one side, as a firm's trial balance does.
		net := c.DebitBalance.Sub(c.CreditBalance)
		c.DebitBalance, c.CreditBalance = decimal.Max(net, decimal.Zero), decimal.Max(net.Neg(), decimal.Zero)
		combined.Accounts = append(combined.Accounts, *c)
		combined.TotalDebits = combined.TotalDebits.Add(c.DebitBalance)
		combined.TotalCredits = combined.TotalCredits.Add(c.CreditBalance)
	}
	return perFirm, combined, nil
}
