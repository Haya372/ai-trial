package user_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

const (
	attemptPassword = "SecurePass1!"
	// minBcryptDuration is well below bcrypt's cost-10 time, so a shorter
	// call cannot have run a comparison.
	minBcryptDuration = 5 * time.Millisecond
)

func newUserWithPassword(t *testing.T) user.User {
	t.Helper()
	pw, err := user.NewPassword(attemptPassword)
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	email, err := user.NewEmail("test@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	return user.New(uuid.New(), email, testDisplayName, pw)
}

func TestUser_ComparePasswordOnce(t *testing.T) {
	withPassword := newUserWithPassword(t)
	passwordless := newPasswordlessUser(t)

	tests := []struct {
		name    string
		u       user.User
		plain   string
		wantErr bool
	}{
		{"correct password", withPassword, attemptPassword, false},
		{"wrong password", withPassword, "WrongPass1!", true},
		// A malformed password still pays the bcrypt cost so it cannot
		// answer faster than a wrong one (#240).
		{"malformed password", withPassword, "short", true},
		// An account without a password costs the same as one with (SPEC-012).
		{"account without a password", passwordless, attemptPassword, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			err := tt.u.ComparePasswordOnce(tt.plain)
			elapsed := time.Since(start)

			if tt.wantErr && !errors.Is(err, user.ErrPasswordMismatch) {
				t.Errorf("ComparePasswordOnce() = %v, want ErrPasswordMismatch", err)
			}
			if !tt.wantErr && err != nil {
				t.Errorf("ComparePasswordOnce() = %v, want nil", err)
			}
			if elapsed < minBcryptDuration {
				t.Errorf("took %v, want at least %v so a bcrypt comparison ran", elapsed, minBcryptDuration)
			}
		})
	}
}

func restoreAttemptUser(t *testing.T, id uuid.UUID, hash string, lockedUntil *time.Time) user.User {
	t.Helper()
	u, err := user.Restore(user.RestoreParams{
		ID: id, Email: user.Email("test@example.com"), DisplayName: testDisplayName,
		PasswordHash: hash, LockedUntil: lockedUntil,
	})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	return u
}

func TestJudgeLockedRow(t *testing.T) {
	id := uuid.New()
	future := lockTestNow.Add(time.Minute)
	past := lockTestNow.Add(-time.Minute)
	compared := restoreAttemptUser(t, id, "$2a$10$compared", nil)

	tests := []struct {
		name    string
		current user.User
		want    user.LockedRowVerdict
	}{
		{"unlocked and unchanged", restoreAttemptUser(t, id, "$2a$10$compared", nil), user.LockedRowAccepted},
		{"lock expired", restoreAttemptUser(t, id, "$2a$10$compared", &past), user.LockedRowAccepted},
		{"locked", restoreAttemptUser(t, id, "$2a$10$compared", &future), user.LockedRowLocked},
		{"locked and changed", restoreAttemptUser(t, id, "$2a$10$reset", &future), user.LockedRowLocked},
		{"password reset after comparison", restoreAttemptUser(t, id, "$2a$10$reset", nil),
			user.LockedRowPasswordChanged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := user.JudgeLockedRow(tt.current, compared, lockTestNow); got != tt.want {
				t.Errorf("JudgeLockedRow() = %v, want %v", got, tt.want)
			}
		})
	}
}
