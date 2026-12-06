package ai

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// ── helpers ───────────────────────────────────────────────────────────────────

// ── contacts ─────────────────────────────────────────────────────────────────

// ── marshalSafe ───────────────────────────────────────────────────────────────

func TestMarshalSafe_errorDoesNotFallbackToRaw(t *testing.T) {
	// A channel is not JSON-serialisable — marshalSafe must return an error,
	// never silently succeed with partial output.
	_, err := marshalSafe(make(chan int))
	require.Error(t, err)
}

func TestSafeRecordCount(t *testing.T) {
	cases := map[string]int{
		`[]`:           0,
		`[{"a":1},{}]`: 2,
		`{"a":1}`:      1,
		``:             0,
		`not json`:     0,
	}
	for in, want := range cases {
		if got := safeRecordCount(in); got != want {
			t.Errorf("safeRecordCount(%q) = %d, want %d", in, got, want)
		}
	}
}
