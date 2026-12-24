package freebusylink

import (
	"slices"
	"time"
)

// ExpandParams is a link's period, weekdays and time window in its timezone.
// The FreeBusyLink aggregate validates the values; StartMinute and EndMinute
// are within 0 to 1440, and Location is not nil.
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
// window has no length after DST adjustment has no window. That covers a
// date the timezone skipped entirely too: every reading on it, 24:00
// included, falls in one gap and moves to the same transition.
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
// may expire. When that date does not exist, it is 0:00 of the next date
// that does.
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
