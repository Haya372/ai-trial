package user_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

var lockTestNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func restoreUser(t *testing.T, failedLoginCount int, lockedUntil *time.Time) user.User {
	t.Helper()
	email, _ := user.NewEmail("test@example.com")
	u, err := user.Restore(user.RestoreParams{
		ID:               uuid.New(),
		Email:            email,
		DisplayName:      "Test User",
		PasswordHash:     "$2a$10$hash",
		FailedLoginCount: failedLoginCount,
		LockedUntil:      lockedUntil,
	})
	if err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	return u
}

func ptr(t time.Time) *time.Time { return &t }

func TestNew_startsUnlockedWithNoFailures(t *testing.T) {
	email, _ := user.NewEmail("test@example.com")
	u := user.New(uuid.New(), email, "Test User", "$2a$10$hash")

	if u.FailedLoginCount() != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", u.FailedLoginCount())
	}
	if u.LockedUntil() != nil {
		t.Errorf("LockedUntil() = %v, want nil", u.LockedUntil())
	}
	if u.PasswordHash() != "$2a$10$hash" {
		t.Errorf("PasswordHash() = %q, want %q", u.PasswordHash(), "$2a$10$hash")
	}
}

func TestRestore_returnsStoredValues(t *testing.T) {
	for _, count := range []int{0, 4} {
		lockedUntil := lockTestNow.Add(time.Minute)
		email, _ := user.NewEmail("test@example.com")
		id := uuid.New()
		u, err := user.Restore(user.RestoreParams{
			ID:               id,
			Email:            email,
			DisplayName:      "Test User",
			PasswordHash:     "$2a$10$hash",
			FailedLoginCount: count,
			LockedUntil:      &lockedUntil,
		})
		if err != nil {
			t.Fatalf("Restore(count=%d) unexpected error: %v", count, err)
		}
		if u.ID() != id || u.Email() != email || u.DisplayName() != "Test User" || u.PasswordHash() != "$2a$10$hash" {
			t.Errorf("Restore(count=%d) returned unexpected identity fields", count)
		}
		if u.FailedLoginCount() != count {
			t.Errorf("FailedLoginCount() = %d, want %d", u.FailedLoginCount(), count)
		}
		if u.LockedUntil() == nil || !u.LockedUntil().Equal(lockedUntil) {
			t.Errorf("LockedUntil() = %v, want %v", u.LockedUntil(), lockedUntil)
		}
	}
}

func TestRestore_rejectsFailedLoginCountOutOfRange(t *testing.T) {
	for _, count := range []int{-1, 5} {
		email, _ := user.NewEmail("test@example.com")
		_, err := user.Restore(user.RestoreParams{
			ID:               uuid.New(),
			Email:            email,
			PasswordHash:     "$2a$10$hash",
			FailedLoginCount: count,
		})
		if err == nil {
			t.Errorf("Restore(count=%d) expected error, got nil", count)
		}
	}
}

func TestLockedUntil_returnsCopy(t *testing.T) {
	lockedUntil := lockTestNow.Add(time.Minute)
	u := restoreUser(t, 0, &lockedUntil)

	*u.LockedUntil() = lockTestNow.Add(time.Hour)
	lockedUntil = lockTestNow.Add(time.Hour)

	if !u.LockedUntil().Equal(lockTestNow.Add(time.Minute)) {
		t.Errorf("LockedUntil() = %v, want %v", u.LockedUntil(), lockTestNow.Add(time.Minute))
	}
}
