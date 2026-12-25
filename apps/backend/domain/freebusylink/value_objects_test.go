package freebusylink_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	fbl "github.com/Haya372/ai-trial/backend/domain/freebusylink"
)

const (
	note          = "Aさん"
	localTimezone = "Local"
)

func TestNewTimezone(t *testing.T) {
	tz, err := fbl.NewTimezone(tokyo)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tz.Name() != tokyo || tz.Location().String() != tokyo {
		t.Errorf("got name %q, location %q", tz.Name(), tz.Location())
	}

	for _, name := range []string{"", localTimezone, "Asia/Nowhere", strings.Repeat("a", 101)} {
		if _, err := fbl.NewTimezone(name); !errors.Is(err, fbl.ErrFreeBusyLinkTimezoneInvalid) {
			t.Errorf("NewTimezone(%q) error = %v, want ErrFreeBusyLinkTimezoneInvalid", name, err)
		}
	}
}

func TestNewWeekdays(t *testing.T) {
	w, err := fbl.NewWeekdays([]int{7, 1, 3})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := w.ISO(); !slices.Equal(got, []int{1, 3, 7}) {
		t.Errorf("ISO() = %v, want [1 3 7]", got)
	}
	if got := w.Values(); !slices.Equal(got, []time.Weekday{time.Monday, time.Wednesday, time.Sunday}) {
		t.Errorf("Values() = %v", got)
	}
	// bit 0 = Monday ... bit 6 = Sunday (SPEC-015 weekday_mask).
	if got := w.Mask(); got != 0b1000101 {
		t.Errorf("Mask() = %b, want 1000101", got)
	}

	if _, err := fbl.NewWeekdays(nil); !errors.Is(err, fbl.ErrFreeBusyLinkNoWeekdaySelected) {
		t.Errorf("NewWeekdays(nil) error = %v, want ErrFreeBusyLinkNoWeekdaySelected", err)
	}
	for _, iso := range [][]int{{0}, {8}, {1, 1}} {
		if _, err := fbl.NewWeekdays(iso); !errors.Is(err, fbl.ErrFreeBusyLinkWeekdaysInvalid) {
			t.Errorf("NewWeekdays(%v) error = %v, want ErrFreeBusyLinkWeekdaysInvalid", iso, err)
		}
	}
}

func TestWeekdaysFromMask(t *testing.T) {
	w, err := fbl.WeekdaysFromMask(0b1000101)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := w.ISO(); !slices.Equal(got, []int{1, 3, 7}) {
		t.Errorf("ISO() = %v, want [1 3 7]", got)
	}
	all, err := fbl.WeekdaysFromMask(127)
	if err != nil || len(all.ISO()) != 7 {
		t.Errorf("WeekdaysFromMask(127) = %v, %v", all.ISO(), err)
	}
	for _, mask := range []int{0, 128, -1} {
		if _, err := fbl.WeekdaysFromMask(mask); !errors.Is(err, fbl.ErrFreeBusyLinkWeekdaysInvalid) {
			t.Errorf("WeekdaysFromMask(%d) error = %v, want ErrFreeBusyLinkWeekdaysInvalid", mask, err)
		}
	}
}

func TestNewTimeWindow(t *testing.T) {
	for _, c := range [][2]int{{0, 1440}, {540, 1080}, {1410, 1440}, {0, 30}} {
		w, err := fbl.NewTimeWindow(c[0], c[1])
		if err != nil {
			t.Errorf("NewTimeWindow(%d, %d): %v", c[0], c[1], err)
			continue
		}
		if w.StartMinute() != c[0] || w.EndMinute() != c[1] {
			t.Errorf("got %d-%d, want %d-%d", w.StartMinute(), w.EndMinute(), c[0], c[1])
		}
	}
	for _, c := range [][2]int{{-30, 60}, {0, 1470}, {15, 60}, {0, 45}, {600, 600}, {660, 600}} {
		if _, err := fbl.NewTimeWindow(c[0], c[1]); !errors.Is(err, fbl.ErrFreeBusyLinkTimeWindowInvalid) {
			t.Errorf("NewTimeWindow(%d, %d) error = %v, want ErrFreeBusyLinkTimeWindowInvalid", c[0], c[1], err)
		}
	}
}

func TestNewRecipientNote(t *testing.T) {
	fifty := strings.Repeat("あ", 50)
	for _, c := range []struct{ in, want string }{
		{"  " + note + "\u3000", note},
		{" \t　", ""},
		{"", ""},
		{" " + fifty + " ", fifty},
	} {
		n, err := fbl.NewRecipientNote(c.in)
		if err != nil {
			t.Errorf("NewRecipientNote(%q): %v", c.in, err)
			continue
		}
		if n.String() != c.want {
			t.Errorf("NewRecipientNote(%q) = %q, want %q", c.in, n.String(), c.want)
		}
	}
	if _, err := fbl.NewRecipientNote(fifty + "あ"); !errors.Is(err, fbl.ErrFreeBusyLinkNoteTooLong) {
		t.Errorf("error = %v, want ErrFreeBusyLinkNoteTooLong", err)
	}
}

func TestToken(t *testing.T) {
	a, err := fbl.GenerateToken()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	b, err := fbl.GenerateToken()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.String() == "" || a.String() == b.String() {
		t.Errorf("tokens %q and %q should be non-empty and differ", a, b)
	}

	sum := sha256.Sum256([]byte("plain"))
	if got := fbl.NewToken("plain").Hash(); got != fbl.NewTokenHash(hex.EncodeToString(sum[:])) {
		t.Errorf("Hash() = %q, want hex SHA-256", got.String())
	}
}
