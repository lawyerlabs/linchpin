package finance

import (
	"testing"
	"time"
)

func TestFirmTodayUsesFirmTimezone(t *testing.T) {
	// 03:30 UTC on 1 May is still 30 April in Toronto.
	now := time.Date(2026, 5, 1, 3, 30, 0, 0, time.UTC)
	for zone, want := range map[string]string{"America/Toronto": "2026-04-30", "": "2026-05-01", "Asia/Tokyo": "2026-05-01"} {
		got, err := firmToday(zone, now)
		if err != nil || got.Format(time.DateOnly) != want || got.Location() != time.UTC {
			t.Errorf("firmToday(%q) = %v, %v; want %s UTC", zone, got, err, want)
		}
	}
	for _, zone := range []string{"Local", "Mars/Olympus"} {
		if _, err := firmToday(zone, now); err == nil {
			t.Errorf("firmToday(%q) accepted an invalid zone", zone)
		}
	}
}
