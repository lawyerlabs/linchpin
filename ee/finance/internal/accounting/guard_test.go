package accounting

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestCalendarDay(t *testing.T) {
	toronto := time.FixedZone("EST", -5*60*60)
	tokyo := time.FixedZone("JST", 9*60*60)
	tests := []struct {
		name string
		in   time.Time
		want time.Time
	}{
		{
			name: "zero instant in UTC normalizes to zero date",
			in:   time.Time{},
			want: time.Time{},
		},
		{
			name: "zero instant in west-of-UTC zone keeps its year-0 calendar date",
			in:   time.Time{}.In(time.FixedZone("west", -5*60*60)),
			want: time.Date(0, 12, 31, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "ordinary date drops time",
			in:   time.Date(2026, 3, 15, 14, 30, 0, 0, time.UTC),
			want: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "west-of-UTC evening keeps its local calendar day",
			in:   time.Date(2026, 3, 15, 23, 45, 0, 0, toronto),
			want: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "east-of-UTC early morning keeps its local calendar day",
			in:   time.Date(2026, 3, 15, 0, 5, 0, 0, tokyo),
			want: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalendarDay(tt.in)
			assert.True(t, got.Equal(tt.want), "got %v want %v", got, tt.want)
			assert.Equal(t, time.UTC, got.Location())
		})
	}
}
