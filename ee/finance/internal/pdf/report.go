package pdf

import (
	"strings"

	"github.com/johnfercher/maroto/v2"
	"github.com/johnfercher/maroto/v2/pkg/components/row"
	"github.com/johnfercher/maroto/v2/pkg/components/text"
	"github.com/johnfercher/maroto/v2/pkg/config"
	"github.com/johnfercher/maroto/v2/pkg/consts/align"
	"github.com/johnfercher/maroto/v2/pkg/consts/fontstyle"
	"github.com/johnfercher/maroto/v2/pkg/consts/orientation"
	"github.com/johnfercher/maroto/v2/pkg/core"
	"github.com/johnfercher/maroto/v2/pkg/props"
)

func GenerateReportPDF(title, period string, columns []string, rows [][]string, moneyFrom int) ([]byte, error) {
	fonts, err := loadNewsreaderFonts()
	if err != nil {
		return nil, err
	}
	m := maroto.New(config.NewBuilder().WithOrientation(orientation.Horizontal).
		WithCustomFonts(fonts).WithPageNumber(props.PageNumber{Pattern: "Page {current} of {total}", Place: props.RightBottom, Size: 8}).Build())
	// A uniform grid would give short labels and money too much space at the
	// expense of names and descriptions. Give the spare columns to the last label.
	widths := make([]int, len(columns))
	for i := range widths {
		widths[i] = 12 / len(columns)
	}
	widths[moneyFrom-1] += 12 % len(columns)
	makeRow := func(values []string, heading bool) core.Row {
		cells := make([]core.Col, len(values))
		for i, value := range values {
			style := props.Text{Size: 9, Left: 1, Right: 1, Top: 1}
			if i >= moneyFrom {
				style.Align = align.Right
			}
			if heading {
				style.Style = fontstyle.Bold
			}
			cells[i] = text.NewCol(widths[i], strings.TrimSpace(value), style)
		}
		return row.New().Add(cells...)
	}
	if err := m.RegisterHeader(
		row.New(8).Add(text.NewCol(12, title, props.Text{Size: 16, Style: fontstyle.Bold})),
		row.New(8).Add(text.NewCol(12, period, props.Text{Size: 10})),
		makeRow(columns, true),
	); err != nil {
		return nil, err
	}
	for _, values := range rows {
		m.AddRows(makeRow(values, false))
	}
	doc, err := generateMarotoPDF(m)
	if err != nil {
		return nil, err
	}
	return doc.GetBytes(), nil
}
