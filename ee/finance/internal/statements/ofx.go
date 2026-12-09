package statements

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// OFX and QFX (Intuit) statement downloads share one format family: OFX 1.x
// SGML bodies and OFX 2.x XML bodies. One scanner covers both because the
// statement element set (<STMTTRN>, <DTPOSTED>, <TRNAMT>, <FITID>) is
// identical; only the envelope and escaping differ. Canadian banks (RBC, TD,
// BMO, CIBC, Scotia, Tangerine, EQ) all export this format — see ADR-002.

var ofxTagPattern = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9._-]*[^>]*>`)

type ofxToken struct {
	text string
	tag  bool
}

var ofxComment = regexp.MustCompile(`(?s)<!--.*?-->`)

func ofxTokenize(content string) []ofxToken {
	tokens := make([]ofxToken, 0, 128)
	rest := ofxComment.ReplaceAllString(content, "")
	for rest != "" {
		loc := ofxTagPattern.FindStringIndex(rest)
		if loc == nil {
			if text := ofxDecodeEntities(strings.TrimSpace(rest)); text != "" {
				tokens = append(tokens, ofxToken{text: text})
			}
			break
		}
		if text := ofxDecodeEntities(strings.TrimSpace(rest[:loc[0]])); text != "" {
			tokens = append(tokens, ofxToken{text: text})
		}
		tokens = append(tokens, ofxToken{tag: true, text: ofxTagPattern.FindString(rest)})
		rest = rest[loc[1]:]
	}
	return tokens
}

var ofxEntityPattern = regexp.MustCompile(`&(amp|lt|gt|quot|apos);`)

func ofxDecodeEntities(value string) string {
	return ofxEntityPattern.ReplaceAllStringFunc(value, func(entity string) string {
		switch entity {
		case "&amp;":
			return "&"
		case "&lt;":
			return "<"
		case "&gt;":
			return ">"
		case "&quot;":
			return `"`
		case "&apos;":
			return "'"
		default:
			return entity
		}
	})
}

func ofxTagName(token ofxToken, open bool) string {
	name := strings.Trim(token.text, "</>")
	name = strings.TrimPrefix(name, "?")
	if idx := strings.IndexByte(name, ' '); idx >= 0 {
		name = name[:idx]
	}
	upper := strings.ToUpper(name)
	if !open && strings.HasPrefix(token.text, "</") {
		return "/" + upper
	}
	return upper
}

func ofxIsClose(token ofxToken) bool {
	return strings.HasPrefix(token.text, "</")
}

// detectOFX reports whether content appears to be an OFX/QFX
// statement download.
func detectOFX(content string) bool {
	upper := strings.ToUpper(content)
	return strings.Contains(upper, "OFXHEADER") ||
		strings.Contains(upper, "<OFX>") ||
		strings.Contains(upper, "<OFX ")
}

type ofxContext struct {
	currency string
	account  string
}

// parseOFX parses OFX 1.x SGML and OFX 2.x XML statement bodies into
// normalized bank transaction rows (money in = +, money out = -).
func parseOFX(content string) ([]Row, error) {
	tokens := ofxTokenize(content)
	if len(tokens) == 0 {
		return nil, fmt.Errorf("parse OFX: no content")
	}

	var rows []Row
	var context ofxContext
	var record map[string]string
	var pending string
	pendingInsideRecord := false

	flush := func() error {
		if record == nil {
			return nil
		}
		row, err := ofxRowFromRecord(record, context)
		if err != nil {
			return err
		}
		rows = append(rows, row)
		record = nil
		pendingInsideRecord = false
		return nil
	}

	for _, token := range tokens {
		if !token.tag {
			if pending == "" {
				continue
			}
			if record != nil && pendingInsideRecord {
				record[strings.ToUpper(pending)] = token.text
			} else {
				ofxApplyContextField(&context, pending, token.text)
			}
			pending = ""
			continue
		}
		name := ofxTagName(token, !ofxIsClose(token))
		switch {
		case name == "/STMTTRN":
			if err := flush(); err != nil {
				return nil, err
			}
		case name == "STMTTRN" && !ofxIsClose(token):
			if err := flush(); err != nil {
				return nil, err
			}
			record = map[string]string{}
			pendingInsideRecord = true
		case name == "/STMTRS":
			if err := flush(); err != nil {
				return nil, err
			}
			context = ofxContext{}
			pendingInsideRecord = false
		case name == "STMTRS" && !ofxIsClose(token):
			if err := flush(); err != nil {
				return nil, err
			}
			context = ofxContext{}
			pendingInsideRecord = false
		default:
			pending = name
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("OFX statement contains no transactions")
	}
	return rows, nil
}

func ofxApplyContextField(context *ofxContext, tag, value string) {
	switch tag {
	case "CURDEF":
		context.currency = value
	case "ACCTID":
		context.account = value
	}
}

func ofxRowFromRecord(record map[string]string, context ofxContext) (Row, error) {
	date, err := ofxDate(record["DTPOSTED"])
	if err != nil {
		return Row{}, fmt.Errorf("OFX transaction %s has invalid date: %w", ofxFITID(record), err)
	}
	amount, err := ofxAmount(record["TRNAMT"])
	if err != nil {
		return Row{}, fmt.Errorf("OFX transaction %s has invalid amount: %w", ofxFITID(record), err)
	}
	name := strings.TrimSpace(record["NAME"])
	memo := strings.TrimSpace(record["MEMO"])
	description := firstNonEmpty(memo, name, record["TRNTYPE"])
	if description == "" {
		description = "bank transaction"
	}
	return Row{
		Date:             date,
		Amount:           amount,
		Currency:         strings.TrimSpace(context.currency),
		SourceAccount:    strings.TrimSpace(context.account),
		Description:      description,
		CounterpartyName: name,
		ExternalID:       strings.TrimSpace(record["FITID"]),
	}, nil
}

func ofxFITID(record map[string]string) string {
	if id := strings.TrimSpace(record["FITID"]); id != "" {
		return id
	}
	return "<unknown>"
}

func ofxDate(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("DTPOSTED is required")
	}
	if len(trimmed) >= 8 && ofxAllDigits(trimmed[:8]) {
		if parsed, err := time.Parse("20060102", trimmed[:8]); err == nil {
			return parsed.Format("2006-01-02"), nil
		}
	}
	parsed, err := parseDate(trimmed)
	if err != nil {
		return "", err
	}
	return parsed.Format("2006-01-02"), nil
}

func ofxAllDigits(value string) bool {
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(value) == 8
}

func ofxAmount(value string) (string, error) {
	amountText := strings.TrimSpace(value)
	if amountText == "" {
		return "", fmt.Errorf("TRNAMT is required")
	}
	amountText = strings.ReplaceAll(amountText, " ", "")
	amountText = strings.ReplaceAll(amountText, ",", "")
	amount, err := decimal.NewFromString(amountText)
	if err != nil {
		return "", err
	}
	return amount.StringFixed(2), nil
}
