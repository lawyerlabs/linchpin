package calendar

import (
	"testing"
	"time"
)

func TestUTCDay(t *testing.T) {
	est := time.FixedZone("EST", -5*60*60)
	tests := []struct {
		name  string
		input time.Time
		want  time.Time
	}{
		{"utc midnight unchanged", time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)},
		{"utc late evening stays same day", time.Date(2026, 3, 31, 23, 59, 59, 999, time.UTC), time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)},
		{"non-utc zone converts to utc day", time.Date(2026, 3, 31, 22, 0, 0, 0, est), time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)},
		{"non-utc zone early same date rolls back", time.Date(2026, 4, 1, 2, 0, 0, 0, est), time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := UTCDay(tt.input)
			if !got.Equal(tt.want) || got.Location() != time.UTC {
				t.Fatalf("UTCDay(%v) = %v (loc %v), want %v UTC", tt.input, got, got.Location(), tt.want)
			}
		})
	}
}
