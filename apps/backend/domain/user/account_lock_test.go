package user_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

const (
	testDisplayName  = "Test User"
	testPasswordHash = "$2a$10$hash"
)

var lockTestNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func restoreUser(t *testing.T, failedLoginCount int, lockedUntil *time.Time) user.User {
	t.Helper()
	email, err := user.NewEmail("test@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	u, err := user.Restore(user.RestoreParams{
		ID:               uuid.New(),
		Email:            email,
		DisplayName:      testDisplayName,
		PasswordHash:     testPasswordHash,
		FailedLoginCount: failedLoginCount,
		LockedUntil:      lockedUntil,
	})
	if err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	return u
}

func TestNew_startsUnlockedWithNoFailures(t *testing.T) {
	email, err := user.NewEmail("test@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	u := user.New(uuid.New(), email, testDisplayName, user.NewPasswordFromHash(testPasswordHash))

	if u.FailedLoginCount() != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", u.FailedLoginCount())
	}
	if u.LockedUntil() != nil {
		t.Errorf("LockedUntil() = %v, want nil", u.LockedUntil())
	}
	if u.PasswordHash() != testPasswordHash {
		t.Errorf("PasswordHash() = %q, want %q", u.PasswordHash(), testPasswordHash)
	}
}

func TestRestore_returnsStoredValues(t *testing.T) {
	for _, count := range []int{0, 4} {
		t.Run(fmt.Sprintf("count %d", count), func(t *testing.T) {
			lockedUntil := lockTestNow.Add(time.Minute)
			email, err := user.NewEmail("test@example.com")
			if err != nil {
				t.Fatalf("user.NewEmail: %v", err)
			}
			id := uuid.New()
			u, err := user.Restore(user.RestoreParams{
				ID:               id,
				Email:            email,
				DisplayName:      testDisplayName,
				PasswordHash:     testPasswordHash,
				FailedLoginCount: count,
				LockedUntil:      &lockedUntil,
			})
			if err != nil {
				t.Fatalf("Restore() unexpected error: %v", err)
			}
			if u.ID() != id || u.Email() != email || u.DisplayName() != testDisplayName || u.PasswordHash() != testPasswordHash {
				t.Error("Restore() returned unexpected identity fields")
			}
			if u.FailedLoginCount() != count {
				t.Errorf("FailedLoginCount() = %d, want %d", u.FailedLoginCount(), count)
			}
			if u.LockedUntil() == nil || !u.LockedUntil().Equal(lockedUntil) {
				t.Errorf("LockedUntil() = %v, want %v", u.LockedUntil(), lockedUntil)
			}
		})
	}
}

func TestRestore_rejectsFailedLoginCountOutOfRange(t *testing.T) {
	for _, count := range []int{-1, 5} {
		t.Run(fmt.Sprintf("count %d", count), func(t *testing.T) {
			email, err := user.NewEmail("test@example.com")
			if err != nil {
				t.Fatalf("user.NewEmail: %v", err)
			}
			_, err = user.Restore(user.RestoreParams{
				ID:               uuid.New(),
				Email:            email,
				PasswordHash:     testPasswordHash,
				FailedLoginCount: count,
			})
			if err == nil {
				t.Error("Restore() expected error, got nil")
			}
		})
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

func TestIsLocked(t *testing.T) {
	cases := []struct {
		name        string
		lockedUntil *time.Time
		want        bool
	}{
		{"never locked", nil, false},
		{"lock ends after now", new(lockTestNow.Add(time.Nanosecond)), true},
		{"lock ends exactly now", new(lockTestNow), false},
		{"lock ended before now", new(lockTestNow.Add(-time.Nanosecond)), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := restoreUser(t, 0, tc.lockedUntil)
			if got := u.IsLocked(lockTestNow); got != tc.want {
				t.Errorf("IsLocked() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRecordLoginFailure_belowThresholdIncrementsCount(t *testing.T) {
	for _, before := range []int{0, 3} {
		t.Run(fmt.Sprintf("count %d", before), func(t *testing.T) {
			u := restoreUser(t, before, nil)

			updated, locked := u.RecordLoginFailure(lockTestNow)

			if locked {
				t.Error("locked = true, want false")
			}
			if updated.FailedLoginCount() != before+1 {
				t.Errorf("FailedLoginCount() = %d, want %d", updated.FailedLoginCount(), before+1)
			}
			if updated.LockedUntil() != nil {
				t.Errorf("LockedUntil() = %v, want nil", updated.LockedUntil())
			}
		})
	}
}

func TestRecordLoginFailure_fifthFailureLocksForFifteenMinutes(t *testing.T) {
	u := restoreUser(t, 4, nil)

	updated, locked := u.RecordLoginFailure(lockTestNow)

	if !locked {
		t.Error("locked = false, want true")
	}
	if updated.FailedLoginCount() != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", updated.FailedLoginCount())
	}
	want := lockTestNow.Add(15 * time.Minute)
	if updated.LockedUntil() == nil || !updated.LockedUntil().Equal(want) {
		t.Errorf("LockedUntil() = %v, want %v", updated.LockedUntil(), want)
	}
	if !updated.IsLocked(lockTestNow) {
		t.Error("IsLocked(now) = false, want true")
	}
	if updated.IsLocked(lockTestNow.Add(15 * time.Minute)) {
		t.Error("IsLocked(now+15m) = true, want false")
	}
}

func TestRecordLoginFailure_whileLockedChangesNothing(t *testing.T) {
	lockedUntil := lockTestNow.Add(time.Minute)
	u := restoreUser(t, 0, &lockedUntil)

	updated, locked := u.RecordLoginFailure(lockTestNow)

	if locked {
		t.Error("locked = true, want false")
	}
	if updated.FailedLoginCount() != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", updated.FailedLoginCount())
	}
	if updated.LockedUntil() == nil || !updated.LockedUntil().Equal(lockedUntil) {
		t.Errorf("LockedUntil() = %v, want %v (not extended)", updated.LockedUntil(), lockedUntil)
	}
}

func TestRecordLoginFailure_afterLockExpiredLocksAgain(t *testing.T) {
	u := restoreUser(t, 4, new(lockTestNow))

	updated, locked := u.RecordLoginFailure(lockTestNow)

	if !locked {
		t.Error("locked = false, want true")
	}
	want := lockTestNow.Add(15 * time.Minute)
	if updated.LockedUntil() == nil || !updated.LockedUntil().Equal(want) {
		t.Errorf("LockedUntil() = %v, want %v", updated.LockedUntil(), want)
	}
}

func TestRecordLoginFailure_leavesReceiverUnchanged(t *testing.T) {
	u := restoreUser(t, 4, nil)

	u.RecordLoginFailure(lockTestNow)

	if u.FailedLoginCount() != 4 || u.LockedUntil() != nil {
		t.Errorf("receiver changed: count=%d lockedUntil=%v", u.FailedLoginCount(), u.LockedUntil())
	}
}

func TestClearLoginFailures_resetsCountAndLock(t *testing.T) {
	cases := []struct {
		name        string
		count       int
		lockedUntil *time.Time
	}{
		{"with failures", 3, nil},
		{"while locked", 0, new(lockTestNow.Add(time.Minute))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := restoreUser(t, tc.count, tc.lockedUntil)

			cleared := u.ClearLoginFailures()

			if cleared.FailedLoginCount() != 0 || cleared.LockedUntil() != nil {
				t.Errorf("got count=%d lockedUntil=%v, want 0 and nil",
					cleared.FailedLoginCount(), cleared.LockedUntil())
			}
			if u.FailedLoginCount() != tc.count {
				t.Errorf("receiver changed: count=%d, want %d", u.FailedLoginCount(), tc.count)
			}
		})
	}
}

func TestResetPassword_replacesHashAndUnlocks(t *testing.T) {
	u := restoreUser(t, 2, new(lockTestNow.Add(time.Minute)))
	newPassword, err := user.NewPassword("NewSecure1!")
	if err != nil {
		t.Fatalf("NewPassword() unexpected error: %v", err)
	}

	reset := u.ResetPassword(newPassword)

	if reset.PasswordHash() != newPassword.Hash() {
		t.Errorf("PasswordHash() = %q, want %q", reset.PasswordHash(), newPassword.Hash())
	}
	if reset.FailedLoginCount() != 0 || reset.LockedUntil() != nil {
		t.Errorf("got count=%d lockedUntil=%v, want 0 and nil", reset.FailedLoginCount(), reset.LockedUntil())
	}
	loginPassword, err := user.NewLoginPassword("NewSecure1!")
	if err != nil {
		t.Fatalf("user.NewLoginPassword: %v", err)
	}
	if err := reset.ComparePassword(loginPassword); err != nil {
		t.Errorf("ComparePassword() with new password returned error: %v", err)
	}
	if u.PasswordHash() != testPasswordHash {
		t.Errorf("receiver changed: PasswordHash()=%q", u.PasswordHash())
	}
}
