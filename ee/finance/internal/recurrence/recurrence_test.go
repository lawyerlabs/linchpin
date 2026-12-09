package recurrence

import (
	"testing"
	"time"
)

func TestAddMonthsKeepsTheScheduledDayAcrossShortMonths(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	tests := []struct {
		name   string
		from   time.Time
		months int
		anchor int
		want   time.Time
	}{
		{"January 31 to February", day(2027, 1, 31), 1, 31, day(2027, 2, 28)},
		{"February 28 back to the 31st", day(2027, 2, 28), 1, 31, day(2027, 3, 31)},
		{"leap February", day(2028, 1, 31), 1, 31, day(2028, 2, 29)},
		{"30-day month", day(2027, 3, 31), 1, 31, day(2027, 4, 30)},
		{"quarter from November 30", day(2027, 11, 30), 3, 30, day(2028, 2, 29)},
		{"year from a leap day", day(2028, 2, 29), 12, 29, day(2029, 2, 28)},
		{"year back to a leap day", day(2031, 2, 28), 12, 29, day(2032, 2, 29)},
		{"December into January", day(2027, 12, 15), 1, 15, day(2028, 1, 15)},
		{"invalid anchor uses from's day", day(2027, 5, 10), 1, 0, day(2027, 6, 10)},
	}
	for _, tt := range tests {
		if got := AddMonths(tt.from, tt.months, tt.anchor); !got.Equal(tt.want) {
			t.Errorf("%s: AddMonths(%s, %d, %d) = %s, want %s", tt.name, tt.from.Format(time.DateOnly), tt.months, tt.anchor, got.Format(time.DateOnly), tt.want.Format(time.DateOnly))
		}
	}
}

func TestAddMonthsKeepsTimeOfDayAndLocation(t *testing.T) {
	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Skip("time zone data unavailable")
	}
	from := time.Date(2027, 1, 31, 6, 0, 0, 0, toronto)
	got := AddMonths(from, 1, 31)
	if got.Location() != toronto || got.Hour() != 6 || got.Day() != 28 {
		t.Fatalf("AddMonths = %s", got)
	}
}
