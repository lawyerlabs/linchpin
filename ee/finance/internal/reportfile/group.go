package reportfile

import (
	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/consolidation"
)

type GroupFirm struct{ ID, Name string }

// GroupTable lays out a consolidated statement: for each firm its source and translated
// amounts, then eliminations, adjustments and the consolidated total. A missing-rate cell is
// blank, never zero. Issues follow the rows so a draft download says why it is a draft.
func GroupTable(title, period, currency string, firms []GroupFirm, rows []consolidation.Row, issues []string) Table {
	t := Table{Title: title, Period: period, Currency: currency, Rows: [][]string{}, moneyFrom: 3}
	t.Columns = []string{"Section", "Account", "Name"}
	for _, f := range firms {
		t.Columns = append(t.Columns, f.Name+" source", f.Name+" translated")
	}
	t.Columns = append(t.Columns, "Eliminations", "Adjustments", "Consolidated")
	money := func(d *decimal.Decimal) string {
		if d == nil {
			return ""
		}
		return d.StringFixed(2)
	}
	for _, r := range rows {
		if len(t.Rows) > MaxRows {
			break
		}
		name := r.Name
		switch r.Kind {
		case consolidation.KindOpeningEarnings:
			name = "Opening retained earnings"
		case consolidation.KindCTA:
			name = "Cumulative translation adjustment"
		}
		cells := []string{r.Section, r.Code, name}
		for _, f := range firms {
			src, ok := r.Source[f.ID]
			tr, trOK := r.Translated[f.ID]
			if !ok && !trOK {
				cells = append(cells, "", "")
				continue
			}
			cells = append(cells, src.StringFixed(2), money(tr))
		}
		cells = append(cells, r.Elimination.StringFixed(2), r.Adjustment.StringFixed(2), money(r.Consolidated))
		t.Rows = append(t.Rows, cells)
	}
	for _, issue := range issues {
		if len(t.Rows) > MaxRows {
			break
		}
		cells := make([]string, len(t.Columns))
		cells[0], cells[2] = "Issue", issue
		t.Rows = append(t.Rows, cells)
	}
	return t
}
