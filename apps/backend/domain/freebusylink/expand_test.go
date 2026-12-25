package freebusylink_test

import (
	"errors"
	"testing"
	"time"

	fbl "github.com/Haya372/ai-trial/backend/domain/freebusylink"
)

const (
	tokyo    = "Asia/Tokyo"
	newYork  = "America/New_York"
	santiago = "America/Santiago"
	berlin   = "Europe/Berlin"
	apia     = "Pacific/Apia"
)

var everyDay = []time.Weekday{
	time.Sunday, time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday,
}

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func mustDate(t *testing.T, y int, m time.Month, d int) fbl.LocalDate {
	t.Helper()
	date, err := fbl.NewLocalDate(y, m, d)
	if err != nil {
		t.Fatalf("NewLocalDate(%d, %d, %d): %v", y, m, d, err)
	}
	return date
}

func utcAt(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// oneDay expands a single date with every weekday selected.
func oneDay(t *testing.T, tz string, d fbl.LocalDate, startMinute, endMinute int) []fbl.DayWindow {
	t.Helper()
	return fbl.ExpandWindows(fbl.ExpandParams{
		StartDate: d, EndDate: d, Weekdays: everyDay,
		StartMinute: startMinute, EndMinute: endMinute, Location: mustLoc(t, tz),
	})
}

func assertWindow(t *testing.T, got []fbl.DayWindow, date fbl.LocalDate, start, end string) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("got %d windows, want 1: %+v", len(got), got)
	}
	w := got[0]
	if w.Date != date || !w.StartAt.Equal(utcAt(start)) || !w.EndAt.Equal(utcAt(end)) {
		t.Errorf("window = {%s %s %s}, want {%s %s %s}",
			w.Date, w.StartAt.Format(time.RFC3339), w.EndAt.Format(time.RFC3339), date, start, end)
	}
	if w.StartAt.Location() != time.UTC || w.EndAt.Location() != time.UTC {
		t.Errorf("window times are not in UTC: %v, %v", w.StartAt.Location(), w.EndAt.Location())
	}
}

func TestNewLocalDate_rejectsDateNotInCalendar(t *testing.T) {
	tests := []struct {
		name string
		y    int
		m    time.Month
		d    int
	}{
		{"day 0", 2027, time.January, 0},
		{"Feb 29 in a common year", 2027, time.February, 29},
		{"day 32", 2027, time.January, 32},
		{"month 13", 2027, 13, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := fbl.NewLocalDate(tt.y, tt.m, tt.d); !errors.Is(err, fbl.ErrLocalDateInvalid) {
				t.Errorf("NewLocalDate(%d, %d, %d) error = %v, want ErrLocalDateInvalid", tt.y, tt.m, tt.d, err)
			}
		})
	}
}

func TestLocalDate_AddDaysAndWeekday(t *testing.T) {
	d := mustDate(t, 2028, time.February, 28)
	next := d.AddDays(1)
	if next != mustDate(t, 2028, time.February, 29) {
		t.Errorf("AddDays(1) = %s, want 2028-02-29", next)
	}
	if next.Weekday() != time.Tuesday {
		t.Errorf("2028-02-29 weekday = %v, want Tuesday", next.Weekday())
	}
	if !d.Before(next) || !next.After(d) || d.After(next) {
		t.Errorf("ordering of %s and %s is wrong", d, next)
	}
}

func TestExpandWindows_keepsSelectedWeekdaysWithinPeriod(t *testing.T) {
	// 2027-01-04 is a Monday; the period runs Mon 01-04 to Mon 01-11.
	got := fbl.ExpandWindows(fbl.ExpandParams{
		StartDate: mustDate(t, 2027, time.January, 4), EndDate: mustDate(t, 2027, time.January, 11),
		Weekdays:    []time.Weekday{time.Monday, time.Wednesday},
		StartMinute: 9 * 60, EndMinute: 18 * 60, Location: mustLoc(t, tokyo),
	})
	window := func(day int) fbl.DayWindow {
		date := mustDate(t, 2027, time.January, day)
		return fbl.DayWindow{
			Date:    date,
			StartAt: utcAt(date.String() + "T00:00:00Z"),
			EndAt:   utcAt(date.String() + "T09:00:00Z"),
		}
	}
	want := []fbl.DayWindow{window(4), window(6), window(11)}
	if len(got) != len(want) {
		t.Fatalf("got %d windows, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Date != want[i].Date || !got[i].StartAt.Equal(want[i].StartAt) || !got[i].EndAt.Equal(want[i].EndAt) {
			t.Errorf("window[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestExpandWindows_endingAtMidnightEndsAtNextDayStart(t *testing.T) {
	d := mustDate(t, 2027, time.January, 4)
	assertWindow(t, oneDay(t, tokyo, d, 22*60, 1440), d, "2027-01-04T13:00:00Z", "2027-01-04T15:00:00Z")
}

func TestExpandWindows_DST(t *testing.T) {
	nySpring := mustDate(t, 2027, time.March, 14)
	nyFall := mustDate(t, 2027, time.November, 7)
	santiagoSpring := mustDate(t, 2027, time.September, 5)
	berlinSpring := mustDate(t, 2027, time.March, 28)
	berlinFall := mustDate(t, 2027, time.October, 31)
	tests := []struct {
		name       string
		tz         string
		date       fbl.LocalDate
		start, end int
		wantStart  string
		wantEnd    string
	}{
		// 2:00-3:00 is skipped; 2:30 moves to the 3:00 EDT transition, keeping 3:00-3:30.
		{"New York skipped start moves to transition", newYork, nySpring, 150, 210,
			"2027-03-14T07:00:00Z", "2027-03-14T07:30:00Z"},
		{"New York 23-hour day", newYork, nySpring, 0, 1440,
			"2027-03-14T05:00:00Z", "2027-03-15T04:00:00Z"},
		// 1:00-2:00 repeats; 1:30 is the first one, in EDT.
		{"New York repeated start is the first", newYork, nyFall, 90, 180,
			"2027-11-07T05:30:00Z", "2027-11-07T08:00:00Z"},
		{"New York 25-hour day", newYork, nyFall, 0, 1440,
			"2027-11-07T04:00:00Z", "2027-11-08T05:00:00Z"},
		// 0:00 is skipped; the day starts at 1:00 -03 and is not dropped.
		{"Santiago skipped midnight moves to transition", santiago, santiagoSpring, 0, 600,
			"2027-09-05T04:00:00Z", "2027-09-05T13:00:00Z"},
		// time.Date resolves Berlin's skipped 2:30 to 03:30 CEST (01:30Z), past the transition.
		{"Berlin skipped start moves to transition", berlin, berlinSpring, 150, 240,
			"2027-03-28T01:00:00Z", "2027-03-28T02:00:00Z"},
		// time.Date resolves Berlin's repeated 2:30 to the second one (01:30Z).
		{"Berlin repeated start is the first", berlin, berlinFall, 150, 240,
			"2027-10-31T00:30:00Z", "2027-10-31T03:00:00Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertWindow(t, oneDay(t, tt.tz, tt.date, tt.start, tt.end), tt.date, tt.wantStart, tt.wantEnd)
		})
	}
}

func TestExpandWindows_dropsZeroLengthDay(t *testing.T) {
	// 2:00-3:00 on New York's spring-forward day is entirely skipped, so both
	// ends become the 3:00 EDT transition.
	got := oneDay(t, newYork, mustDate(t, 2027, time.March, 14), 120, 180)
	if len(got) != 0 {
		t.Errorf("got %+v, want no windows", got)
	}
	// The neighboring hour proves the day itself is expanded.
	assertWindow(t, oneDay(t, newYork, mustDate(t, 2027, time.March, 14), 120, 240),
		mustDate(t, 2027, time.March, 14), "2027-03-14T07:00:00Z", "2027-03-14T08:00:00Z")
}

func TestExpandWindows_dropsDateRemovedFromCalendar(t *testing.T) {
	// Samoa skipped 2011-12-30 entirely when it moved across the date line.
	got := fbl.ExpandWindows(fbl.ExpandParams{
		StartDate: mustDate(t, 2011, time.December, 29), EndDate: mustDate(t, 2011, time.December, 31),
		Weekdays: everyDay, StartMinute: 9 * 60, EndMinute: 10 * 60, Location: mustLoc(t, apia),
	})
	dates := make([]string, 0, len(got))
	for _, w := range got {
		dates = append(dates, w.Date.String())
	}
	if len(dates) != 2 || dates[0] != "2011-12-29" || dates[1] != "2011-12-31" {
		t.Errorf("dates = %v, want [2011-12-29 2011-12-31]", dates)
	}
}

func TestExpandWindows_midnightEndBeforeRemovedDateIsNextExistingMidnight(t *testing.T) {
	// 2011-12-29 24:00 (-10) is 2011-12-31 0:00 (+14), the next day that exists.
	d := mustDate(t, 2011, time.December, 29)
	assertWindow(t, oneDay(t, apia, d, 22*60, 1440), d, "2011-12-30T08:00:00Z", "2011-12-30T10:00:00Z")
}

func TestPeriodEnd(t *testing.T) {
	tests := []struct {
		name string
		tz   string
		end  fbl.LocalDate
		want string
	}{
		{"next day midnight", tokyo, mustDate(t, 2027, time.January, 31), "2027-01-31T15:00:00Z"},
		// 2027-09-05 0:00 is skipped in Santiago; the transition is 1:00 -03.
		{"next day midnight skipped", santiago, mustDate(t, 2027, time.September, 4), "2027-09-05T04:00:00Z"},
		{"next day removed from calendar", apia, mustDate(t, 2011, time.December, 29), "2011-12-30T10:00:00Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fbl.PeriodEnd(tt.end, mustLoc(t, tt.tz))
			if !got.Equal(utcAt(tt.want)) || got.Location() != time.UTC {
				t.Errorf("PeriodEnd(%s, %s) = %v, want %s", tt.end, tt.tz, got, tt.want)
			}
		})
	}
}
