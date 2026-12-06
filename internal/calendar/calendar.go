// Package calendar holds pure calendar-date helpers shared across packages.
package calendar

import "time"

// UTCDay returns midnight UTC on the calendar day of value as observed in UTC.
func UTCDay(value time.Time) time.Time {
	utcValue := value.UTC()
	return time.Date(utcValue.Year(), utcValue.Month(), utcValue.Day(), 0, 0, 0, 0, time.UTC)
}
