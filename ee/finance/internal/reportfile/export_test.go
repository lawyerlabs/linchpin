package reportfile

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"io"
	"strings"
	"testing"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/stretchr/testify/require"
)

func TestExportProtectsLabelsAndPreservesAmounts(t *testing.T) {
	table := Table{
		Title: "Aged receivables", Period: "2026-04-01", Currency: "CAD",
		Columns: []string{"Contact", "Balance"}, moneyFrom: 1,
		Rows: [][]string{
			{"\t=1+1", "-1.25"},
			{"A & B", "1234567890123456.78"},
		},
	}
	body, _, err := table.Encode("csv")
	require.NoError(t, err)
	rows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	require.NoError(t, err)
	require.Equal(t, []string{"'\t=1+1", "-1.25"}, rows[2])

	body, _, err = table.Encode("xlsx")
	require.NoError(t, err)
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	sheet, err := z.Open("xl/worksheets/sheet1.xml")
	require.NoError(t, err)
	xml, err := io.ReadAll(sheet)
	require.NoError(t, err)
	require.NoError(t, sheet.Close())
	require.Contains(t, string(xml), `<c><v>-1.25</v></c>`)
	require.Contains(t, string(xml), `<c t="inlineStr"><is><t xml:space="preserve">1234567890123456.78</t>`)
	require.Contains(t, string(xml), "A &amp; B")
	require.NotContains(t, string(xml), "<f>")
}

func TestTableAndFilesRejectOversizedContent(t *testing.T) {
	for _, table := range []Table{
		{Rows: make([][]string, MaxRows+1)},
		{Rows: [][]string{{strings.Repeat("A", maxCellBytes+1)}}},
	} {
		require.ErrorIs(t, table.CheckSize(), accounting.ErrReportSize)
		for _, format := range []string{"csv", "pdf", "xlsx"} {
			content, _, err := table.Encode(format)
			require.ErrorIs(t, err, accounting.ErrReportSize)
			require.Empty(t, content)
		}
	}
}
