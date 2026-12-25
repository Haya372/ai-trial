package freebusylink

import (
	"fmt"
	"time"
)

// LocalDate is a calendar date in a link's timezone, without time or zone.
type LocalDate struct {
	year  int
	month time.Month
	day   int
}

func NewLocalDate(year int, month time.Month, day int) (LocalDate, error) {
	if month < time.January || month > time.December || day < 1 || day > daysIn(year, month) {
		return LocalDate{}, fmt.Errorf("%w: %04d-%02d-%02d", ErrLocalDateInvalid, year, month, day)
	}
	return LocalDate{year: year, month: month, day: day}, nil
}

// LocalDateOf returns the date of t in t's own location.
func LocalDateOf(t time.Time) LocalDate {
	y, m, d := t.Date()
	return LocalDate{year: y, month: m, day: d}
}

func (d LocalDate) Year() int               { return d.year }
func (d LocalDate) Month() time.Month       { return d.month }
func (d LocalDate) Day() int                { return d.day }
func (d LocalDate) Before(o LocalDate) bool { return d.asUTC().Before(o.asUTC()) }
func (d LocalDate) After(o LocalDate) bool  { return d.asUTC().After(o.asUTC()) }

func (d LocalDate) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.year, d.month, d.day)
}

func (d LocalDate) AddDays(n int) LocalDate {
	return LocalDateOf(time.Date(d.year, d.month, d.day+n, 0, 0, 0, 0, time.UTC))
}

func (d LocalDate) Weekday() time.Weekday { return d.asUTC().Weekday() }

// asUTC places the date on UTC's calendar, which has no skipped days, so
// calendar arithmetic does not depend on any timezone's transitions.
func (d LocalDate) asUTC() time.Time {
	return time.Date(d.year, d.month, d.day, 0, 0, 0, 0, time.UTC)
}

func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
