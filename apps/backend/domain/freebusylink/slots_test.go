package freebusylink_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	fbl "github.com/Haya372/ai-trial/backend/domain/freebusylink"
)

// The windows are 9:00-18:00 UTC so slot times read as plain clock times.
func window(t *testing.T, day int) fbl.DayWindow {
	t.Helper()
	return fbl.DayWindow{
		Date:    mustDate(t, 2027, time.January, day),
		StartAt: time.Date(2027, time.January, day, 9, 0, 0, 0, time.UTC),
		EndAt:   time.Date(2027, time.January, day, 18, 0, 0, 0, time.UTC),
	}
}

func at(day, hh, mm, ss int) time.Time {
	return time.Date(2027, time.January, day, hh, mm, ss, 0, time.UTC)
}

func event(start, end time.Time) fbl.Interval { return fbl.Interval{StartAt: start, EndAt: end} }

// beforeAll is a viewing time before every window in these tests.
var beforeAll = at(1, 0, 0, 0)

// describe renders days as "date: 09:00-10:00 free, ...; date: ..." so a
// mismatch shows every slot at once.
func describe(days []fbl.DaySlots) string {
	parts := make([]string, 0, len(days))
	for _, d := range days {
		slots := make([]string, 0, len(d.Slots))
		for _, s := range d.Slots {
			if s.StartAt.Location() != time.UTC || s.EndAt.Location() != time.UTC {
				slots = append(slots, "non-UTC slot")
				continue
			}
			slots = append(slots, fmt.Sprintf("%s-%s %s",
				s.StartAt.Format("02T15:04:05"), s.EndAt.Format("02T15:04:05"), s.Status))
		}
		parts = append(parts, d.Date.String()+": "+strings.Join(slots, ", "))
	}
	return strings.Join(parts, "; ")
}

func TestBuildDaySlots(t *testing.T) {
	const allFree = "2027-01-04: 04T09:00:00-04T18:00:00 free"
	tests := []struct {
		name   string
		events []fbl.Interval
		want   string
	}{
		{"no events", nil,
			allFree},
		{"event covering the window", []fbl.Interval{event(at(4, 8, 0, 0), at(4, 19, 0, 0))},
			"2027-01-04: 04T09:00:00-04T18:00:00 busy"},
		{"event overlapping the start", []fbl.Interval{event(at(4, 8, 0, 0), at(4, 10, 0, 0))},
			"2027-01-04: 04T09:00:00-04T10:00:00 busy, 04T10:00:00-04T18:00:00 free"},
		{"event inside the window", []fbl.Interval{event(at(4, 12, 0, 0), at(4, 13, 0, 0))},
			"2027-01-04: 04T09:00:00-04T12:00:00 free, 04T12:00:00-04T13:00:00 busy, 04T13:00:00-04T18:00:00 free"},
		{"event ending at the window start", []fbl.Interval{event(at(4, 8, 0, 0), at(4, 9, 0, 0))},
			allFree},
		{"event starting at the window end", []fbl.Interval{event(at(4, 18, 0, 0), at(4, 19, 0, 0))},
			allFree},
		{"overlapping events merge",
			[]fbl.Interval{event(at(4, 12, 0, 0), at(4, 14, 0, 0)), event(at(4, 10, 0, 0), at(4, 13, 0, 0))},
			"2027-01-04: 04T09:00:00-04T10:00:00 free, 04T10:00:00-04T14:00:00 busy, 04T14:00:00-04T18:00:00 free"},
		{"event inside another event merges into it",
			[]fbl.Interval{event(at(4, 10, 0, 0), at(4, 14, 0, 0)), event(at(4, 11, 0, 0), at(4, 12, 0, 0))},
			"2027-01-04: 04T09:00:00-04T10:00:00 free, 04T10:00:00-04T14:00:00 busy, 04T14:00:00-04T18:00:00 free"},
		{"adjacent events merge",
			[]fbl.Interval{event(at(4, 10, 0, 0), at(4, 11, 0, 0)), event(at(4, 11, 0, 0), at(4, 12, 0, 0))},
			"2027-01-04: 04T09:00:00-04T10:00:00 free, 04T10:00:00-04T12:00:00 busy, 04T12:00:00-04T18:00:00 free"},
		{"seconds widen to whole minutes", []fbl.Interval{event(at(4, 10, 0, 30), at(4, 10, 59, 1))},
			"2027-01-04: 04T09:00:00-04T10:00:00 free, 04T10:00:00-04T11:00:00 busy, 04T11:00:00-04T18:00:00 free"},
		// The gap is under a minute, so rounding makes the events touch.
		{"events less than a minute apart merge",
			[]fbl.Interval{event(at(4, 10, 0, 0), at(4, 11, 0, 0)), event(at(4, 11, 0, 30), at(4, 12, 0, 0))},
			"2027-01-04: 04T09:00:00-04T10:00:00 free, 04T10:00:00-04T12:00:00 busy, 04T12:00:00-04T18:00:00 free"},
		{"event shorter than a minute is busy for that minute", []fbl.Interval{event(at(4, 10, 0, 10), at(4, 10, 0, 20))},
			"2027-01-04: 04T09:00:00-04T10:00:00 free, 04T10:00:00-04T10:01:00 busy, 04T10:01:00-04T18:00:00 free"},
		{"zero-length event is not busy", []fbl.Interval{event(at(4, 10, 0, 0), at(4, 10, 0, 0))},
			allFree},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := describe(fbl.BuildDaySlots([]fbl.DayWindow{window(t, 4)}, tt.events, beforeAll))
			if got != tt.want {
				t.Errorf("events %+v:\n got  %s\n want %s", tt.events, got, tt.want)
			}
		})
	}
}

func TestBuildDaySlots_eventAcrossDaysIsBusyInEachWindow(t *testing.T) {
	windows := []fbl.DayWindow{window(t, 4), window(t, 5)}
	events := []fbl.Interval{event(at(4, 17, 0, 0), at(5, 10, 0, 0))}
	want := "2027-01-04: 04T09:00:00-04T17:00:00 free, 04T17:00:00-04T18:00:00 busy; " +
		"2027-01-05: 05T09:00:00-05T10:00:00 busy, 05T10:00:00-05T18:00:00 free"
	if got := describe(fbl.BuildDaySlots(windows, events, beforeAll)); got != want {
		t.Errorf("\n got  %s\n want %s", got, want)
	}
}

func TestBuildDaySlots_viewingTime(t *testing.T) {
	windows := []fbl.DayWindow{window(t, 4), window(t, 5)}
	events := []fbl.Interval{event(at(4, 12, 0, 0), at(4, 13, 0, 0))}
	tests := []struct {
		name string
		now  time.Time
		want string
	}{
		{"before the windows keeps them whole", at(4, 8, 59, 59),
			"2027-01-04: 04T09:00:00-04T12:00:00 free, 04T12:00:00-04T13:00:00 busy, 04T13:00:00-04T18:00:00 free; " +
				"2027-01-05: 05T09:00:00-05T18:00:00 free"},
		{"inside a slot starts it at now rounded up", at(4, 10, 15, 1),
			"2027-01-04: 04T10:16:00-04T12:00:00 free, 04T12:00:00-04T13:00:00 busy, 04T13:00:00-04T18:00:00 free; " +
				"2027-01-05: 05T09:00:00-05T18:00:00 free"},
		{"on a whole minute keeps that minute", at(4, 12, 30, 0),
			"2027-01-04: 04T12:30:00-04T13:00:00 busy, 04T13:00:00-04T18:00:00 free; " +
				"2027-01-05: 05T09:00:00-05T18:00:00 free"},
		{"at a slot end drops the slot", at(4, 13, 0, 0),
			"2027-01-04: 04T13:00:00-04T18:00:00 free; 2027-01-05: 05T09:00:00-05T18:00:00 free"},
		// 17:59:30 rounds up to 18:00, the window's end, so the day has no slot.
		{"rounding up to the window end drops the day", at(4, 17, 59, 30),
			"2027-01-05: 05T09:00:00-05T18:00:00 free"},
		{"after every window returns no days", at(5, 18, 0, 0), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describe(fbl.BuildDaySlots(windows, events, tt.now)); got != tt.want {
				t.Errorf("now %s:\n got  %s\n want %s", tt.now.Format(time.RFC3339), got, tt.want)
			}
		})
	}
}

func TestCeilMinute(t *testing.T) {
	tests := []struct {
		name string
		in   time.Time
		want time.Time
	}{
		{"whole minute", at(4, 10, 0, 0), at(4, 10, 0, 0)},
		{"seconds", at(4, 10, 0, 1), at(4, 10, 1, 0)},
		{"nanoseconds", at(4, 10, 0, 0).Add(time.Nanosecond), at(4, 10, 1, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fbl.CeilMinute(tt.in); !got.Equal(tt.want) {
				t.Errorf("CeilMinute(%s) = %s, want %s", tt.in.Format(time.RFC3339Nano), got, tt.want)
			}
		})
	}
}
