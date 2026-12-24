package freebusylink

import (
	"slices"
	"time"
)

// ExpandParams is a link's period, weekdays and time window in its timezone.
// Callers pass validated values: StartMinute and EndMinute within 0 to 1440,
// and Location not nil.
type ExpandParams struct {
	StartDate   LocalDate
	EndDate     LocalDate
	Weekdays    []time.Weekday
	StartMinute int
	EndMinute   int
	Location    *time.Location
}

// DayWindow is one day's time window in UTC, from StartAt up to but not
// including EndAt.
type DayWindow struct {
	Date    LocalDate
	StartAt time.Time
	EndAt   time.Time
}

// ExpandWindows returns the time window of each date in the period that falls
// on one of the weekdays, in date order (ADR-050 decision 5). A date whose
// window has no length after DST adjustment has no window. That also drops a
// date the timezone skipped entirely, so the SPEC-015 rule for a skipped
// start date needs no separate check: every reading on it falls in the same
// gap and resolves to the transition that ends it, and 24:00 is either in
// that gap too or is the transition itself.
func ExpandWindows(p ExpandParams) []DayWindow {
	var windows []DayWindow
	for d := p.StartDate; !d.After(p.EndDate); d = d.AddDays(1) {
		if !slices.Contains(p.Weekdays, d.Weekday()) {
			continue
		}
		start := wallClockToUTC(d, p.StartMinute, p.Location)
		end := wallClockToUTC(d, p.EndMinute, p.Location)
		if !start.Before(end) {
			continue
		}
		windows = append(windows, DayWindow{Date: d, StartAt: start, EndAt: end})
	}
	return windows
}

// PeriodEnd returns 0:00 of the day after endDate in loc: the latest a link
// may expire. When that date does not exist, it is the transition that ends
// the skipped date (0:00 of 2011-12-31 for Pacific/Apia's 2011-12-30).
func PeriodEnd(endDate LocalDate, loc *time.Location) time.Time {
	return wallClockToUTC(endDate.AddDays(1), 0, loc)
}

// wallClockToUTC returns the instant that reads as minute minutes after 0:00
// of d in loc. A repeated reading is the first instance, as for recurring
// events. A skipped reading is the transition right after it, unlike
// recurring events: a window is a range to show, and the offset before the
// gap would drop the real time after it (ADR-050 decision 5).
//
// time.Date is not used on its own because it resolves these readings in
// different directions depending on the zone.
func wallClockToUTC(d LocalDate, minute int, loc *time.Location) time.Time {
	want := time.Date(d.year, d.month, d.day, 0, minute, 0, 0, time.UTC)
	t := time.Date(d.year, d.month, d.day, 0, minute, 0, 0, loc)

	// Every instant that reads as want lies in t's zone period or a
	// neighboring one; the earliest of them is the first instance.
	start, end := t.ZoneBounds()
	var first time.Time
	for _, o := range []time.Time{start.Add(-time.Nanosecond), t, end} {
		_, offset := o.Zone()
		inst := want.Add(-time.Duration(offset) * time.Second)
		if naiveWallClock(inst.In(loc)).Equal(want) && (first.IsZero() || inst.Before(first)) {
			first = inst
		}
	}
	if !first.IsZero() {
		return first.UTC()
	}

	// want falls in a gap, which ends at the boundary of t's zone period on
	// want's side.
	if naiveWallClock(t).After(want) {
		return start.UTC()
	}
	return end.UTC()
}

// naiveWallClock returns t's wall-clock reading as if it were UTC, so wall
// clocks in different offsets can be compared.
func naiveWallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}
