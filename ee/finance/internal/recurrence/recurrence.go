// Package recurrence advances recurring schedules by calendar months without drifting at
// month ends.
package recurrence

import "time"

// AddMonths returns the date months after from, on anchorDay, or on the last day of the target
// month when that month is shorter. Passing the schedule's original day as anchorDay keeps a
// schedule that starts on January 31 at February 28, then March 31, instead of settling on the
// 28th. The time of day and location of from are kept. An anchorDay outside 1 to 31 uses
// from's day.
func AddMonths(from time.Time, months, anchorDay int) time.Time {
	if anchorDay < 1 || anchorDay > 31 {
		anchorDay = from.Day()
	}
	year, month, _ := from.Date()
	first := time.Date(year, month+time.Month(months), 1, from.Hour(), from.Minute(), from.Second(), from.Nanosecond(), from.Location())
	day := min(anchorDay, first.AddDate(0, 1, -1).Day())
	return first.AddDate(0, 0, day-1)
}
