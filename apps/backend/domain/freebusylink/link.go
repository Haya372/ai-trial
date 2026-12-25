package freebusylink

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// maxPeriodDays counts both the start and the end date (SPEC-015).
const maxPeriodDays = 60

// FreeBusyLink is the aggregate root of one link that shares the issuer's
// free/busy time. Its values cannot change after issuance (SPEC-015).
type FreeBusyLink interface {
	ID() uuid.UUID
	UserID() uuid.UUID
	TokenHash() TokenHash
	RecipientNote() RecipientNote
	StartDate() LocalDate
	EndDate() LocalDate
	Weekdays() Weekdays
	TimeWindow() TimeWindow
	Timezone() Timezone
	ExpiresAt() time.Time
	CreatedAt() time.Time
	// IsExpired treats ExpiresAt itself as expired (SPEC-015).
	IsExpired(now time.Time) bool
	// Windows expands the link into UTC windows anew on every call, so a
	// change to the timezone's rules after issuance applies (ADR-050).
	Windows() []DayWindow
}

type linkEntity struct {
	id        uuid.UUID
	userID    uuid.UUID
	tokenHash TokenHash
	note      RecipientNote
	startDate LocalDate
	endDate   LocalDate
	weekdays  Weekdays
	window    TimeWindow
	timezone  Timezone
	expiresAt time.Time
	createdAt time.Time
}

func (l *linkEntity) ID() uuid.UUID                { return l.id }
func (l *linkEntity) UserID() uuid.UUID            { return l.userID }
func (l *linkEntity) TokenHash() TokenHash         { return l.tokenHash }
func (l *linkEntity) RecipientNote() RecipientNote { return l.note }
func (l *linkEntity) StartDate() LocalDate         { return l.startDate }
func (l *linkEntity) EndDate() LocalDate           { return l.endDate }
func (l *linkEntity) Weekdays() Weekdays           { return l.weekdays }
func (l *linkEntity) TimeWindow() TimeWindow       { return l.window }
func (l *linkEntity) Timezone() Timezone           { return l.timezone }
func (l *linkEntity) ExpiresAt() time.Time         { return l.expiresAt }
func (l *linkEntity) CreatedAt() time.Time         { return l.createdAt }

func (l *linkEntity) IsExpired(now time.Time) bool { return !now.Before(l.expiresAt) }

func (l *linkEntity) Windows() []DayWindow {
	return ExpandWindows(ExpandParams{
		StartDate:   l.startDate,
		EndDate:     l.endDate,
		Weekdays:    l.weekdays.Values(),
		StartMinute: l.window.startMinute,
		EndMinute:   l.window.endMinute,
		Location:    l.timezone.loc,
	})
}

// IssueParams is the input of a new link. Now is the time the use case reads
// once per request and uses for every check (SPEC-015); it also becomes the
// link's CreatedAt.
type IssueParams struct {
	ID            uuid.UUID
	UserID        uuid.UUID
	TokenHash     TokenHash
	RecipientNote string
	StartDate     LocalDate
	EndDate       LocalDate
	// Weekdays are numbered 1 (Monday) to 7 (Sunday), as in the API.
	Weekdays    []int
	StartMinute int
	EndMinute   int
	Timezone    string
	ExpiresAt   time.Time
	Now         time.Time
}

// IssueError holds every error Issue detected, so the screen can show them
// under all the fields at once (SPEC-015).
type IssueError struct {
	errs []error
}

func (e *IssueError) Errors() []error { return slices.Clone(e.errs) }
func (e *IssueError) Unwrap() []error { return e.errs }

func (e *IssueError) Error() string {
	msgs := make([]string, len(e.errs))
	for i, err := range e.errs {
		msgs[i] = err.Error()
	}
	return "free/busy link is invalid: " + strings.Join(msgs, "; ")
}

// Issue returns an *IssueError with every error it detects, skipping the
// checks that SPEC-015 POST /free-busy-links steps 3 and 5 skip when their
// inputs are invalid.
func Issue(p IssueParams) (FreeBusyLink, error) {
	note, noteErr := NewRecipientNote(p.RecipientNote)
	tz, tzErr := NewTimezone(p.Timezone)
	periodErr := checkPeriod(p.StartDate, p.EndDate)
	weekdays, wdErr := NewWeekdays(p.Weekdays)
	window, winErr := NewTimeWindow(p.StartMinute, p.EndMinute)
	l := &linkEntity{
		id: p.ID, userID: p.UserID, tokenHash: p.TokenHash, note: note,
		startDate: p.StartDate, endDate: p.EndDate, weekdays: weekdays, window: window,
		timezone: tz, expiresAt: p.ExpiresAt, createdAt: p.Now,
	}

	// "Today" and the end of the period depend on the timezone, so they are
	// left unchecked without one.
	var startErr error
	if tzErr == nil {
		startErr = l.checkStartDate(p.Now)
	}
	errs := nonNil(noteErr, tzErr, startErr, periodErr, wdErr, winErr)
	expiryErrs := l.checkExpiry(p.Now, tzErr == nil)
	errs = append(errs, expiryErrs...)
	// Expanding inputs that are already rejected would add NoMatchingDay on
	// top of the error that explains it (SPEC-015).
	if tzErr == nil && periodErr == nil && wdErr == nil && winErr == nil {
		if err := l.checkWindows(p.Now, len(expiryErrs) == 0); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return nil, &IssueError{errs: errs}
	}
	return l, nil
}

func checkPeriod(start, end LocalDate) error {
	if end.Before(start) {
		return fmt.Errorf("%w: %s-%s", ErrFreeBusyLinkEndBeforeStart, start, end)
	}
	if start.AddDays(maxPeriodDays - 1).Before(end) {
		return fmt.Errorf("%w: %s-%s", ErrFreeBusyLinkPeriodTooLong, start, end)
	}
	return nil
}

func (l *linkEntity) checkStartDate(now time.Time) error {
	if l.startDate.Before(LocalDateOf(now.In(l.timezone.loc))) {
		return fmt.Errorf("%w: %s", ErrFreeBusyLinkStartDatePast, l.startDate)
	}
	return nil
}

func (l *linkEntity) checkExpiry(now time.Time, hasTimezone bool) []error {
	var errs []error
	if !l.expiresAt.After(now) {
		errs = append(errs, fmt.Errorf("%w: %s", ErrFreeBusyLinkExpiresAtNotInFuture, l.expiresAt))
	}
	if hasTimezone && l.expiresAt.After(PeriodEnd(l.endDate, l.timezone.loc)) {
		errs = append(errs, fmt.Errorf("%w: %s", ErrFreeBusyLinkExpiresAtAfterPeriod, l.expiresAt))
	}
	return errs
}

// checkWindows leaves out NoFutureWindow while ExpiresAt itself is rejected,
// because that check is judged against ExpiresAt (SPEC-015 POST
// /free-busy-links step 5).
func (l *linkEntity) checkWindows(now time.Time, expiryOK bool) error {
	windows := l.Windows()
	if len(windows) == 0 {
		return ErrFreeBusyLinkNoMatchingDay
	}
	if expiryOK && !hasVisibleWindow(windows, CeilMinute(now), l.expiresAt) {
		return ErrFreeBusyLinkNoFutureWindow
	}
	return nil
}

func nonNil(errs ...error) []error {
	return slices.DeleteFunc(errs, func(err error) bool { return err == nil })
}

// hasVisibleWindow compares with the rounded-up now, as viewing does, so a
// link issued at 17:59:30 for a window ending at 18:00 is rejected instead
// of showing nothing (SPEC-015).
func hasVisibleWindow(windows []DayWindow, nowCeil, expiresAt time.Time) bool {
	return slices.ContainsFunc(windows, func(w DayWindow) bool {
		return w.EndAt.After(nowCeil) && w.StartAt.Before(expiresAt)
	})
}

type RestoreParams struct {
	ID            uuid.UUID
	UserID        uuid.UUID
	TokenHash     TokenHash
	RecipientNote string
	StartDate     LocalDate
	EndDate       LocalDate
	WeekdayMask   int
	StartMinute   int
	EndMinute     int
	Timezone      string
	ExpiresAt     time.Time
	CreatedAt     time.Time
}

// Restore rebuilds a stored link. It skips the checks against now (start
// date, expiry, visible windows), which a stored link fails as time passes,
// and the period checks, which the DB's CHECK constraint enforces.
func Restore(p RestoreParams) (FreeBusyLink, error) {
	note, noteErr := NewRecipientNote(p.RecipientNote)
	weekdays, wdErr := WeekdaysFromMask(p.WeekdayMask)
	window, winErr := NewTimeWindow(p.StartMinute, p.EndMinute)
	tz, tzErr := NewTimezone(p.Timezone)
	if err := errors.Join(noteErr, wdErr, winErr, tzErr); err != nil {
		return nil, fmt.Errorf("restore free/busy link %s: %w", p.ID, err)
	}
	return &linkEntity{
		id: p.ID, userID: p.UserID, tokenHash: p.TokenHash, note: note,
		startDate: p.StartDate, endDate: p.EndDate, weekdays: weekdays, window: window,
		timezone: tz, expiresAt: p.ExpiresAt, createdAt: p.CreatedAt,
	}, nil
}
