package freebusylink_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	fbl "github.com/Haya372/ai-trial/backend/domain/freebusylink"
)

// baseIssue is a valid link issued at 10:00 JST on Monday 2027-01-04 for
// that week, every day, 9:00-18:00, expiring at the latest allowed time.
func baseIssue(t *testing.T) fbl.IssueParams {
	t.Helper()
	return fbl.IssueParams{
		ID:            uuid.New(),
		UserID:        uuid.New(),
		TokenHash:     fbl.NewToken("plain").Hash(),
		RecipientNote: "  " + note + " ",
		StartDate:     mustDate(t, 2027, time.January, 4),
		EndDate:       mustDate(t, 2027, time.January, 10),
		Weekdays:      []int{1, 2, 3, 4, 5, 6, 7},
		StartMinute:   9 * 60,
		EndMinute:     18 * 60,
		Timezone:      tokyo,
		ExpiresAt:     time.Date(2027, time.January, 10, 15, 0, 0, 0, time.UTC),
		Now:           time.Date(2027, time.January, 4, 1, 0, 0, 0, time.UTC),
	}
}

func issueErrors(t *testing.T, err error) []error {
	t.Helper()
	var ie *fbl.IssueError
	if !errors.As(err, &ie) {
		t.Fatalf("error = %v, want *IssueError", err)
	}
	return ie.Errors()
}

func TestIssue_valid(t *testing.T) {
	p := baseIssue(t)
	l, err := fbl.Issue(p)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if l.ID() != p.ID || l.UserID() != p.UserID || l.TokenHash() != p.TokenHash {
		t.Errorf("ids or token hash not kept")
	}
	if l.RecipientNote().String() != note {
		t.Errorf("RecipientNote() = %q, want trimmed", l.RecipientNote())
	}
	if l.StartDate() != p.StartDate || l.EndDate() != p.EndDate {
		t.Errorf("period = %s-%s", l.StartDate(), l.EndDate())
	}
	if got := l.Weekdays().ISO(); !slices.Equal(got, p.Weekdays) {
		t.Errorf("Weekdays() = %v", got)
	}
	if l.TimeWindow().StartMinute() != p.StartMinute || l.TimeWindow().EndMinute() != p.EndMinute {
		t.Errorf("TimeWindow() = %d-%d", l.TimeWindow().StartMinute(), l.TimeWindow().EndMinute())
	}
	if l.Timezone().Name() != tokyo {
		t.Errorf("Timezone() = %q", l.Timezone().Name())
	}
	if !l.ExpiresAt().Equal(p.ExpiresAt) || !l.CreatedAt().Equal(p.Now) {
		t.Errorf("ExpiresAt() = %s, CreatedAt() = %s", l.ExpiresAt(), l.CreatedAt())
	}

	windows := l.Windows()
	if len(windows) != 7 {
		t.Fatalf("len(Windows()) = %d, want 7", len(windows))
	}
	if want := time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC); !windows[0].StartAt.Equal(want) {
		t.Errorf("first window starts at %s, want %s", windows[0].StartAt, want)
	}
}

func TestIssue_acceptsBoundaries(t *testing.T) {
	cases := map[string]func(p *fbl.IssueParams){
		"start date is today in the link's timezone": func(p *fbl.IssueParams) {
			// 00:30 JST on 2027-01-05 is still 2027-01-04 in UTC.
			p.Now = time.Date(2027, time.January, 4, 15, 30, 0, 0, time.UTC)
			p.StartDate = mustDate(t, 2027, time.January, 5)
		},
		"one-day period": func(p *fbl.IssueParams) {
			p.EndDate = p.StartDate
			p.ExpiresAt = time.Date(2027, time.January, 4, 15, 0, 0, 0, time.UTC)
		},
		"exactly 60 days": func(p *fbl.IssueParams) {
			p.EndDate = mustDate(t, 2027, time.March, 4)
		},
		"window ends a minute after the rounded-up now": func(p *fbl.IssueParams) {
			p.EndDate = p.StartDate
			p.ExpiresAt = time.Date(2027, time.January, 4, 15, 0, 0, 0, time.UTC)
			p.Now = time.Date(2027, time.January, 4, 8, 59, 0, 0, time.UTC) // 17:59:00 JST
		},
		"expiry a minute after the only window starts": func(p *fbl.IssueParams) {
			p.StartDate = mustDate(t, 2027, time.January, 11)
			p.EndDate = p.StartDate
			p.ExpiresAt = time.Date(2027, time.January, 11, 0, 1, 0, 0, time.UTC) // 9:01 JST
		},
		"empty recipient note": func(p *fbl.IssueParams) { p.RecipientNote = " 　" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := baseIssue(t)
			mutate(&p)
			if _, err := fbl.Issue(p); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestIssue_rejectsEachError(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(p *fbl.IssueParams)
		want   error
	}{
		{"note too long", func(p *fbl.IssueParams) { p.RecipientNote = strings.Repeat("あ", 51) },
			fbl.ErrFreeBusyLinkNoteTooLong},
		{"timezone Local", func(p *fbl.IssueParams) { p.Timezone = localTimezone },
			fbl.ErrFreeBusyLinkTimezoneInvalid},
		{"start date before today in the link's timezone", func(p *fbl.IssueParams) {
			// 00:30 JST on 2027-01-05, when 2027-01-04 is still today in UTC.
			p.Now = time.Date(2027, time.January, 4, 15, 30, 0, 0, time.UTC)
		}, fbl.ErrFreeBusyLinkStartDatePast},
		{"end before start", func(p *fbl.IssueParams) {
			p.StartDate = mustDate(t, 2027, time.January, 6)
			p.EndDate = mustDate(t, 2027, time.January, 5)
			p.ExpiresAt = time.Date(2027, time.January, 5, 15, 0, 0, 0, time.UTC)
		}, fbl.ErrFreeBusyLinkEndBeforeStart},
		{"61 days", func(p *fbl.IssueParams) { p.EndDate = mustDate(t, 2027, time.March, 5) },
			fbl.ErrFreeBusyLinkPeriodTooLong},
		{"no weekday", func(p *fbl.IssueParams) { p.Weekdays = nil },
			fbl.ErrFreeBusyLinkNoWeekdaySelected},
		{"invalid weekday", func(p *fbl.IssueParams) { p.Weekdays = []int{1, 8} },
			fbl.ErrFreeBusyLinkWeekdaysInvalid},
		{"window ends at its start", func(p *fbl.IssueParams) { p.EndMinute = p.StartMinute },
			fbl.ErrFreeBusyLinkTimeWindowInvalid},
		{"expiry at now", func(p *fbl.IssueParams) { p.ExpiresAt = p.Now },
			fbl.ErrFreeBusyLinkExpiresAtNotInFuture},
		{"expiry after the period", func(p *fbl.IssueParams) { p.ExpiresAt = p.ExpiresAt.Add(time.Second) },
			fbl.ErrFreeBusyLinkExpiresAtAfterPeriod},
		{"no selected weekday in the period", func(p *fbl.IssueParams) {
			p.EndDate = p.StartDate // Monday
			p.Weekdays = []int{2}
			p.ExpiresAt = time.Date(2027, time.January, 4, 15, 0, 0, 0, time.UTC)
		}, fbl.ErrFreeBusyLinkNoMatchingDay},
		{"only window skipped by DST", func(p *fbl.IssueParams) {
			p.Timezone = newYork
			p.StartDate = mustDate(t, 2027, time.March, 14)
			p.EndDate = p.StartDate
			p.StartMinute, p.EndMinute = 2*60, 3*60
			p.ExpiresAt = time.Date(2027, time.March, 15, 4, 0, 0, 0, time.UTC)
		}, fbl.ErrFreeBusyLinkNoMatchingDay},
		{"only window ends before the rounded-up now", func(p *fbl.IssueParams) {
			p.EndDate = p.StartDate
			p.ExpiresAt = time.Date(2027, time.January, 4, 15, 0, 0, 0, time.UTC)
			p.Now = time.Date(2027, time.January, 4, 8, 59, 30, 0, time.UTC) // 17:59:30 JST
		}, fbl.ErrFreeBusyLinkNoFutureWindow},
		{"expiry at the start of the only window", func(p *fbl.IssueParams) {
			p.StartDate = mustDate(t, 2027, time.January, 11)
			p.EndDate = p.StartDate
			p.ExpiresAt = time.Date(2027, time.January, 11, 0, 0, 0, 0, time.UTC) // 9:00 JST
		}, fbl.ErrFreeBusyLinkNoFutureWindow},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := baseIssue(t)
			c.mutate(&p)
			_, err := fbl.Issue(p)
			if got := issueErrors(t, err); len(got) != 1 || !errors.Is(got[0], c.want) {
				t.Errorf("errors = %v, want only %v", got, c.want)
			}
		})
	}
}

func TestIssue_returnsAllDetectedErrorsInOrder(t *testing.T) {
	p := baseIssue(t)
	p.RecipientNote = strings.Repeat("a", 51)
	p.Now = time.Date(2027, time.January, 4, 15, 30, 0, 0, time.UTC)
	p.EndDate = mustDate(t, 2027, time.January, 3)
	p.Weekdays = nil
	p.StartMinute = 15
	p.ExpiresAt = p.Now

	_, err := fbl.Issue(p)
	got := issueErrors(t, err)
	want := []error{
		fbl.ErrFreeBusyLinkNoteTooLong,
		fbl.ErrFreeBusyLinkStartDatePast,
		fbl.ErrFreeBusyLinkEndBeforeStart,
		fbl.ErrFreeBusyLinkNoWeekdaySelected,
		fbl.ErrFreeBusyLinkTimeWindowInvalid,
		fbl.ErrFreeBusyLinkExpiresAtNotInFuture,
		fbl.ErrFreeBusyLinkExpiresAtAfterPeriod,
	}
	if len(got) != len(want) {
		t.Fatalf("errors = %v, want %v", got, want)
	}
	for i := range want {
		if !errors.Is(got[i], want[i]) {
			t.Errorf("errors[%d] = %v, want %v", i, got[i], want[i])
		}
	}
	if errors.Is(err, fbl.ErrFreeBusyLinkPeriodTooLong) {
		t.Errorf("errors.Is matched an error that was not detected")
	}
	if !errors.Is(err, fbl.ErrFreeBusyLinkNoteTooLong) {
		t.Errorf("errors.Is(err, ErrFreeBusyLinkNoteTooLong) = false")
	}
}

func TestIssue_invalidTimezoneSkipsChecksThatNeedIt(t *testing.T) {
	p := baseIssue(t)
	p.Timezone = "Asia/Nowhere"
	p.StartDate = mustDate(t, 2027, time.January, 1)                      // past in any timezone
	p.ExpiresAt = time.Date(2027, time.February, 1, 0, 0, 0, 0, time.UTC) // after any period end
	p.Weekdays = []int{2}
	p.EndDate = p.StartDate // no Tuesday

	_, err := fbl.Issue(p)
	if got := issueErrors(t, err); len(got) != 1 || !errors.Is(got[0], fbl.ErrFreeBusyLinkTimezoneInvalid) {
		t.Errorf("errors = %v, want only ErrFreeBusyLinkTimezoneInvalid", got)
	}
}

func TestIssue_noteErrorComesBeforeTimezoneError(t *testing.T) {
	p := baseIssue(t)
	p.RecipientNote = strings.Repeat("a", 51)
	p.Timezone = localTimezone
	_, err := fbl.Issue(p)
	got := issueErrors(t, err)
	if len(got) != 2 || !errors.Is(got[0], fbl.ErrFreeBusyLinkNoteTooLong) ||
		!errors.Is(got[1], fbl.ErrFreeBusyLinkTimezoneInvalid) {
		t.Errorf("errors = %v, want [NoteTooLong TimezoneInvalid]", got)
	}
}

func TestIssue_skipsExpansionWhenItsInputsAreInvalid(t *testing.T) {
	// Each case would add NoMatchingDay or NoFutureWindow if expanded, on
	// top of the error that already explains it.
	for name, mutate := range map[string]func(p *fbl.IssueParams){
		"end before start": func(p *fbl.IssueParams) { p.EndDate = mustDate(t, 2027, time.January, 3) },
		"61 days": func(p *fbl.IssueParams) {
			p.StartDate = mustDate(t, 2027, time.January, 5)
			p.EndDate = mustDate(t, 2027, time.March, 6)
			p.Weekdays = []int{1, 2, 3, 4, 5, 6, 7}
			p.ExpiresAt = time.Date(2027, time.January, 5, 0, 0, 0, 0, time.UTC) // 9:00 JST, the first start
		},
		"no weekday":      func(p *fbl.IssueParams) { p.Weekdays = nil },
		"invalid weekday": func(p *fbl.IssueParams) { p.Weekdays = []int{8} },
		"invalid window":  func(p *fbl.IssueParams) { p.StartMinute = 15 },
	} {
		t.Run(name, func(t *testing.T) {
			p := baseIssue(t)
			p.EndDate = p.StartDate // Monday
			p.Weekdays = []int{2}
			p.ExpiresAt = time.Date(2027, time.January, 4, 15, 0, 0, 0, time.UTC)
			mutate(&p)
			_, err := fbl.Issue(p)
			if errors.Is(err, fbl.ErrFreeBusyLinkNoMatchingDay) || errors.Is(err, fbl.ErrFreeBusyLinkNoFutureWindow) {
				t.Errorf("errors = %v, want no expansion errors", issueErrors(t, err))
			}
		})
	}
}

func TestIssue_expiryErrorSkipsNoFutureWindow(t *testing.T) {
	// The expiry error already explains why nothing can be shown.
	p := baseIssue(t)
	p.EndDate = p.StartDate
	p.Now = time.Date(2027, time.January, 4, 9, 30, 0, 0, time.UTC) // 18:30 JST, after the window
	p.ExpiresAt = p.Now
	_, err := fbl.Issue(p)
	if got := issueErrors(t, err); len(got) != 1 || !errors.Is(got[0], fbl.ErrFreeBusyLinkExpiresAtNotInFuture) {
		t.Errorf("errors = %v, want only ErrFreeBusyLinkExpiresAtNotInFuture", got)
	}
}

func TestIsExpired(t *testing.T) {
	l, err := fbl.Issue(baseIssue(t))
	if err != nil {
		t.Fatal(err)
	}
	at := l.ExpiresAt()
	if l.IsExpired(at.Add(-time.Nanosecond)) {
		t.Errorf("expired just before ExpiresAt")
	}
	if !l.IsExpired(at) {
		t.Errorf("not expired at ExpiresAt")
	}
}

func TestRestore(t *testing.T) {
	p := baseIssue(t)
	r := fbl.RestoreParams{
		ID:            p.ID,
		UserID:        p.UserID,
		TokenHash:     p.TokenHash,
		RecipientNote: note,
		// Restoring skips the checks against now: a stored link may have
		// started in the past.
		StartDate:   mustDate(t, 2020, time.January, 1),
		EndDate:     mustDate(t, 2020, time.January, 1),
		WeekdayMask: 0b0000101,
		StartMinute: p.StartMinute,
		EndMinute:   p.EndMinute,
		Timezone:    tokyo,
		ExpiresAt:   time.Date(2019, time.December, 31, 15, 0, 0, 0, time.UTC),
		CreatedAt:   time.Date(2019, time.December, 30, 0, 0, 0, 0, time.UTC),
	}
	l, err := fbl.Restore(r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := l.Weekdays().ISO(); !slices.Equal(got, []int{1, 3}) {
		t.Errorf("Weekdays() = %v, want [1 3]", got)
	}
	if !l.CreatedAt().Equal(r.CreatedAt) || l.Timezone().Name() != tokyo || l.RecipientNote().String() != note {
		t.Errorf("restored fields not kept")
	}

	for name, mutate := range map[string]func(r *fbl.RestoreParams){
		"timezone": func(r *fbl.RestoreParams) { r.Timezone = localTimezone },
		"mask":     func(r *fbl.RestoreParams) { r.WeekdayMask = 0 },
		"window":   func(r *fbl.RestoreParams) { r.EndMinute = r.StartMinute },
		"note":     func(r *fbl.RestoreParams) { r.RecipientNote = strings.Repeat("a", 51) },
	} {
		bad := r
		mutate(&bad)
		if _, err := fbl.Restore(bad); err == nil {
			t.Errorf("Restore with invalid %s succeeded", name)
		}
	}
}
