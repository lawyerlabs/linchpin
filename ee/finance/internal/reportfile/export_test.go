package reportfile

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"io"
	"testing"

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
