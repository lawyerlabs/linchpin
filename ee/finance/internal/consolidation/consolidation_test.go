package consolidation

import (
	"github.com/shopspring/decimal"
	"testing"
)

func d(v string) decimal.Decimal { return decimal.RequireFromString(v) }
func TestBuildTranslatesEliminatesAndAdjusts(t *testing.T) {
	r := Build([]Source{{"a", "100", "ASSET", d("10")}, {"b", "100", "ASSET", d("20")}}, map[string]Rate{"a": {Value: d("1")}, "b": {Value: d("2")}}, []Elimination{{"100", "ASSET", "e", d("-5")}}, []Adjustment{{"100", "ASSET", "j", d("3")}})
	if !r.Final || !r.Lines[0].Total.Equal(d("48")) {
		t.Fatalf("%+v", r)
	}
}
func TestBuildMissingRateIsDraft(t *testing.T) {
	r := Build([]Source{{"a", "100", "ASSET", d("1")}}, nil, nil, nil)
	if r.Final || len(r.Reasons) != 1 {
		t.Fatalf("%+v", r)
	}
}
