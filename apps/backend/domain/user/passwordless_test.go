package user_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

func newPasswordlessUser(t *testing.T) user.User {
	t.Helper()
	email, err := user.NewEmail("sso@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	return user.NewWithoutPassword(uuid.New(), email, testDisplayName)
}

func restorePasswordlessUser(t *testing.T, failedLoginCount int, lockedUntil *time.Time) user.User {
	t.Helper()
	email, err := user.NewEmail("sso@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	u, err := user.Restore(user.RestoreParams{
		ID:               uuid.New(),
		Email:            email,
		DisplayName:      testDisplayName,
		FailedLoginCount: failedLoginCount,
		LockedUntil:      lockedUntil,
	})
	if err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	return u
}

func TestNewWithoutPassword_returnsAccessibleFields(t *testing.T) {
	email, err := user.NewEmail("sso@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	id := uuid.New()

	u := user.NewWithoutPassword(id, email, testDisplayName)

	if u.ID() != id {
		t.Errorf("ID() = %v, want %v", u.ID(), id)
	}
	if u.Email() != email {
		t.Errorf("Email() = %v, want %v", u.Email(), email)
	}
	if u.DisplayName() != testDisplayName {
		t.Errorf("DisplayName() = %q, want %q", u.DisplayName(), testDisplayName)
	}
	if u.PasswordHash() != "" {
		t.Errorf("PasswordHash() = %q, want empty", u.PasswordHash())
	}
	if u.FailedLoginCount() != 0 || u.LockedUntil() != nil {
		t.Errorf("got count=%d lockedUntil=%v, want 0 and nil", u.FailedLoginCount(), u.LockedUntil())
	}
}

func TestHasPassword(t *testing.T) {
	cases := []struct {
		name string
		u    user.User
		want bool
	}{
		{"created without password", newPasswordlessUser(t), false},
		{"restored without password", restorePasswordlessUser(t, 0, nil), false},
		{"restored with password", restoreUser(t, 0, nil), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.u.HasPassword(); got != tc.want {
				t.Errorf("HasPassword() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHasPassword_afterResetPassword(t *testing.T) {
	password, err := user.NewPassword("NewSecure1!")
	if err != nil {
		t.Fatalf("NewPassword() unexpected error: %v", err)
	}

	reset := newPasswordlessUser(t).ResetPassword(password)

	if !reset.HasPassword() {
		t.Error("HasPassword() = false after ResetPassword, want true")
	}
}

func TestComparePassword_withoutPasswordAlwaysMismatches(t *testing.T) {
	loginPassword, err := user.NewLoginPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewLoginPassword: %v", err)
	}

	err = newPasswordlessUser(t).ComparePassword(loginPassword)

	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("ComparePassword() error = %v, want ErrPasswordMismatch", err)
	}
}

func TestRecordLoginFailure_withoutPasswordChangesNothing(t *testing.T) {
	u := restorePasswordlessUser(t, 0, nil)

	updated, locked := u.RecordLoginFailure(lockTestNow)

	if locked {
		t.Error("locked = true, want false")
	}
	if updated.FailedLoginCount() != 0 || updated.LockedUntil() != nil {
		t.Errorf("got count=%d lockedUntil=%v, want 0 and nil",
			updated.FailedLoginCount(), updated.LockedUntil())
	}
}
