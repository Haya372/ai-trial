package freebusylink

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Haya372/ai-trial/backend/domain/securetoken"
)

const (
	maxTimezoneLength = 100
	maxNoteLength     = 50
	minutesPerDay     = 24 * 60
	minuteStep        = 30
)

// Timezone is the IANA time zone of the device that issued the link. The
// period, weekdays and time window are read in it (ADR-050).
type Timezone struct {
	name string
	loc  *time.Location
}

func NewTimezone(name string) (Timezone, error) {
	// time.LoadLocation maps "" to UTC and "Local" to the server's zone, which
	// would make the windows depend on where the server runs.
	if name == "" || name == "Local" || utf8.RuneCountInString(name) > maxTimezoneLength {
		return Timezone{}, fmt.Errorf("%w: %q", ErrFreeBusyLinkTimezoneInvalid, name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return Timezone{}, fmt.Errorf("%w: %q", ErrFreeBusyLinkTimezoneInvalid, name)
	}
	return Timezone{name: name, loc: loc}, nil
}

func (z Timezone) Name() string             { return z.name }
func (z Timezone) Location() *time.Location { return z.loc }

// Weekdays is the set of weekdays a link covers. The API numbers them 1
// (Monday) to 7 (Sunday) and the DB stores them as a mask with bit 0 for
// Monday (SPEC-015).
type Weekdays struct {
	mask int
}

const allWeekdaysMask = 1<<7 - 1

func NewWeekdays(iso []int) (Weekdays, error) {
	if len(iso) == 0 {
		return Weekdays{}, ErrFreeBusyLinkNoWeekdaySelected
	}
	mask := 0
	for _, d := range iso {
		if d < 1 || d > 7 || mask&(1<<(d-1)) != 0 {
			return Weekdays{}, fmt.Errorf("%w: %v", ErrFreeBusyLinkWeekdaysInvalid, iso)
		}
		mask |= 1 << (d - 1)
	}
	return Weekdays{mask: mask}, nil
}

func WeekdaysFromMask(mask int) (Weekdays, error) {
	if mask < 1 || mask > allWeekdaysMask {
		return Weekdays{}, fmt.Errorf("%w: mask %d", ErrFreeBusyLinkWeekdaysInvalid, mask)
	}
	return Weekdays{mask: mask}, nil
}

func (w Weekdays) Mask() int { return w.mask }

// ISO returns the weekdays from Monday (1) to Sunday (7).
func (w Weekdays) ISO() []int {
	var days []int
	for d := 1; d <= 7; d++ {
		if w.mask&(1<<(d-1)) != 0 {
			days = append(days, d)
		}
	}
	return days
}

// Values returns the weekdays in the order of ISO.
func (w Weekdays) Values() []time.Weekday {
	iso := w.ISO()
	days := make([]time.Weekday, len(iso))
	for i, d := range iso {
		days[i] = time.Weekday(d % 7)
	}
	return days
}

// TimeWindow is the part of each day a link covers, in minutes after 0:00 on
// the link's wall clock.
type TimeWindow struct {
	startMinute int
	endMinute   int
}

func NewTimeWindow(startMinute, endMinute int) (TimeWindow, error) {
	if startMinute < 0 || endMinute > minutesPerDay || startMinute >= endMinute ||
		startMinute%minuteStep != 0 || endMinute%minuteStep != 0 {
		return TimeWindow{}, fmt.Errorf("%w: %d-%d", ErrFreeBusyLinkTimeWindowInvalid, startMinute, endMinute)
	}
	return TimeWindow{startMinute: startMinute, endMinute: endMinute}, nil
}

func (w TimeWindow) StartMinute() int { return w.startMinute }
func (w TimeWindow) EndMinute() int   { return w.endMinute }

// RecipientNote is the issuer's memo of whom the link was given to.
type RecipientNote struct {
	value string
}

// NewRecipientNote counts code points, as the screen and the DB's
// char_length do (SPEC-015).
func NewRecipientNote(s string) (RecipientNote, error) {
	trimmed := strings.TrimSpace(s)
	if utf8.RuneCountInString(trimmed) > maxNoteLength {
		return RecipientNote{}, ErrFreeBusyLinkNoteTooLong
	}
	return RecipientNote{value: trimmed}, nil
}

func (n RecipientNote) String() string { return n.value }

// Token is the plaintext token in a link's URL. It is returned only once, at
// issuance; callers must persist only its Hash() (ADR-028).
type Token struct {
	value string
}

func GenerateToken() (Token, error) {
	v, err := securetoken.Generate()
	if err != nil {
		return Token{}, err
	}
	return Token{value: v}, nil
}

// NewToken wraps a plaintext token from a request URL so it can be hashed and
// looked up.
func NewToken(value string) Token { return Token{value: value} }

func (t Token) String() string { return t.value }

func (t Token) Hash() TokenHash { return TokenHash{value: securetoken.Hash(t.value)} }

// TokenHash is the stored hash of a plaintext Token.
type TokenHash struct {
	value string
}

// NewTokenHash wraps a hash value read from storage.
func NewTokenHash(value string) TokenHash { return TokenHash{value: value} }

func (h TokenHash) String() string { return h.value }
