package statements

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const ofxSampleSGML = `OFXHEADER:100
DATA:OFXSGML
VERSION:102
SECURITY:NONE
ENCODING:USASCII
CHARSET:1252

<OFX>
<BANKMSGSRSV1>
<STMTTRNRS>
<TRNUID>0
<STATUS><CODE>0<SEVERITY>INFO
<STMTRS>
<CURDEF>CAD
<BANKACCTFROM>
<BANKID>003</BANKID>
<ACCTID>45521999</ACCTID>
<ACCTTYPE>CHECKING</ACCTTYPE>
</BANKACCTFROM>
<BANKTRANLIST>
<DTSTART>20260301</DTSTART>
<DTEND>20260331</DTEND>
<STMTTRN>
<TRNTYPE>DEBIT</TRNTYPE>
<DTPOSTED>20260304120000.000[-05:EST]</DTPOSTED>
<TRNAMT>-42.50</TRNAMT>
<FITID>202603041</FITID>
<NAME>J &amp; R TRADING</NAME>
<MEMO>POS PURCHASE - OFFICE SUPPLIES</MEMO>
</STMTTRN>
<STMTTRN>
<TRNTYPE>CREDIT</TRNTYPE>
<DTPOSTED>20260315235959</DTPOSTED>
<TRNAMT>1200.00</TRNAMT>
<FITID>202603152</FITID>
<NAME>CLIENT DEPOSIT</NAME>
</STMTTRN>
</BANKTRANLIST>
<LEDGERBAL><BALAMT>-44219.81<DTASOF>20260331</DTASOF></LEDGERBAL>
</STMTRS>
</STMTTRNRS>
</BANKMSGSRSV1>
</OFX>`

const ofxSampleQFXXML = `<?xml version="1.0" encoding="UTF-8"?>
<OFX>
  <BANKMSGSRSV1>
    <STMTTRNRS>
      <STMTRS>
        <CURDEF>CAD</CURDEF>
        <BANKACCTFROM>
          <BANKID>003</BANKID>
          <ACCTID>45522222</ACCTID>
          <ACCTTYPE>CHECKING</ACCTTYPE>
        </BANKACCTFROM>
        <BANKTRANLIST>
          <STMTTRN>
            <TRNTYPE>DEBIT</TRNTYPE>
            <DTPOSTED>2026-04-02</DTPOSTED>
            <TRNAMT>-15.75</TRNAMT>
            <FITID>TX-1001</FITID>
            <NAME>Wise Transfer</NAME>
            <MEMO>Wise Clearing</MEMO>
          </STMTTRN>
        </BANKTRANLIST>
      </STMTRS>
    </STMTTRNRS>
  </BANKMSGSRSV1>
</OFX>`

func TestDetectTransactions(t *testing.T) {
	require.True(t, detectOFX(ofxSampleSGML))
	require.True(t, detectOFX(ofxSampleQFXXML))
	require.False(t, detectOFX("date,amount,description\n"))
}

func TestParseTransactionsSGML(t *testing.T) {
	rows, err := parseOFX(ofxSampleSGML)
	require.NoError(t, err)
	require.Len(t, rows, 2)

	first := rows[0]
	require.Equal(t, "2026-03-04", first.Date)
	require.Equal(t, "-42.50", first.Amount)
	require.Equal(t, "45521999", first.SourceAccount)
	require.Equal(t, "202603041", first.ExternalID)
	require.Equal(t, "J & R TRADING", first.CounterpartyName)
	require.Equal(t, "POS PURCHASE - OFFICE SUPPLIES", first.Description)

	second := rows[1]
	require.Equal(t, "2026-03-15", second.Date)
	require.Equal(t, "1200.00", second.Amount)
	require.Equal(t, "CLIENT DEPOSIT", second.CounterpartyName)
	require.Equal(t, "CLIENT DEPOSIT", second.Description)
}

func TestParseTransactionsQFXXML(t *testing.T) {
	rows, err := parseOFX(ofxSampleQFXXML)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "2026-04-02", rows[0].Date)
	require.Equal(t, "-15.75", rows[0].Amount)
	require.Equal(t, "45522222", rows[0].SourceAccount)
	require.Equal(t, "TX-1001", rows[0].ExternalID)
}

func TestParseTransactionsErrorsWithoutTransactions(t *testing.T) {
	_, err := parseOFX("OFXHEADER:100\n<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>CAD</CURDEF></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>")
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "no transactions"), err.Error())
}

func TestParseTransactionsInvalidAmount(t *testing.T) {
	bad := strings.Replace(ofxSampleSGML, "<TRNAMT>-42.50</TRNAMT>", "<TRNAMT>not-a-number</TRNAMT>", 1)
	_, err := parseOFX(bad)
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "invalid amount"), err.Error())
}

func TestOFXShortDateAndComments(t *testing.T) {
	_, err := Parse("OFXHEADER:100\n<OFX><STMTTRN><TRNTYPE>DEBIT<DTPOSTED>2026<TRNAMT>-1<FITID>a<NAME>x</STMTTRN></OFX>", "ofx")
	require.Error(t, err)
	rows, err := Parse("OFXHEADER:100\n<OFX><!-- <STMTTRN><DTPOSTED>20260101<TRNAMT>999<FITID>fake</STMTTRN> --><STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20260102<TRNAMT>-1.00<FITID>real<NAME>x</STMTTRN></OFX>", "ofx")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "real", rows[0].ExternalID)
}
