package accounting

import (
	"testing"
	"time"
)

func TestRecurringRunIssueDatesFollowTheScheduler(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	end := day(3, 31)
	tests := []struct {
		name string
		t    recurringTemplate
		want []time.Time
	}{
		{"monthly keeps the 31st", recurringTemplate{Frequency: "MONTHLY", StartDate: day(1, 31), NextGenerationDate: day(1, 31), PaymentTermsDays: 14},
			[]time.Time{day(2, 14), day(3, 14), day(4, 14)}},
		// Two missed runs catch up one per day from the cutoff, then the schedule resumes.
		{"overdue runs catch up daily", recurringTemplate{Frequency: "WEEKLY", StartDate: day(1, 1), NextGenerationDate: day(1, 1), PaymentTermsDays: 0, EndDate: &end},
			[]time.Time{day(1, 10), day(1, 11), day(1, 15), day(1, 22), day(1, 29)}},
		{"already run today", recurringTemplate{Frequency: "MONTHLY", StartDate: day(1, 10), NextGenerationDate: day(1, 10), LastScheduledDate: ptr(day(1, 10)), PaymentTermsDays: 0},
			[]time.Time{day(1, 11), day(2, 10), day(3, 10), day(4, 10)}},
		{"ended", recurringTemplate{Frequency: "WEEKLY", StartDate: day(1, 1), NextGenerationDate: day(4, 1), EndDate: &end}, nil},
	}
	for _, tt := range tests {
		got := tt.t.runIssueDates(day(1, 10), day(1, 10).AddDate(0, 0, 7*ForecastWeeks))
		for i := range got {
			got[i] = got[i].AddDate(0, 0, tt.t.PaymentTermsDays)
		}
		if tt.name == "overdue runs catch up daily" {
			got = got[:min(len(got), 5)]
		}
		if len(got) != len(tt.want) {
			t.Fatalf("%s: got %v, want %v", tt.name, got, tt.want)
		}
		for i := range got {
			if !got[i].Equal(tt.want[i]) {
				t.Errorf("%s: run %d due %s, want %s", tt.name, i, got[i].Format(time.DateOnly), tt.want[i].Format(time.DateOnly))
			}
		}
	}
}

func ptr[T any](v T) *T { return &v }
