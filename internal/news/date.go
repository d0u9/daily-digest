package news

import "time"

// A day is written 2026-09-27 and a month 2026-09.
const (
	dayOnly   = time.DateOnly
	monthOnly = "2006-01"
)

// IsMonth tells a month from a day or anything else.
func IsMonth(text string) bool {
	_, err := time.Parse(monthOnly, text)
	return err == nil
}

// ParseDate reads a day, or a month as its first day.
func ParseDate(text string) (time.Time, error) {
	if month, err := time.Parse(monthOnly, text); err == nil {
		return month, nil
	}
	return time.Parse(dayOnly, text)
}

// monthOf returns the month of a day.
func monthOf(day string) string { return day[:min(len(day), len(monthOnly))] }

// yearOf returns the year of a month or a day.
func yearOf(date string) string { return date[:min(len(date), len("2006"))] }

// Month returns the month of the issue.
func (h Head) Month() string { return monthOf(h.Date) }
