package user_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

const newTestPasswordHash = "$2a$10$newhash"

func TestChangePassword_replacesHashAndClearsFailuresAndLock(t *testing.T) {
	u := restoreUser(t, 3, new(lockTestNow.Add(time.Minute)))

	changed, err := u.ChangePassword(user.NewPasswordFromHash(newTestPasswordHash))
	if err != nil {
		t.Fatalf("ChangePassword() unexpected error: %v", err)
	}

	if changed.PasswordHash() != newTestPasswordHash {
		t.Errorf("PasswordHash() = %q, want %q", changed.PasswordHash(), newTestPasswordHash)
	}
	if changed.FailedLoginCount() != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", changed.FailedLoginCount())
	}
	if changed.LockedUntil() != nil {
		t.Errorf("LockedUntil() = %v, want nil", changed.LockedUntil())
	}
	if u.PasswordHash() != testPasswordHash || u.FailedLoginCount() != 3 || u.LockedUntil() == nil {
		t.Errorf("receiver changed: hash=%q count=%d lockedUntil=%v",
			u.PasswordHash(), u.FailedLoginCount(), u.LockedUntil())
	}
}

func TestChangePassword_withoutPasswordReturnsErrPasswordNotSet(t *testing.T) {
	u := newPasswordlessUser(t)

	changed, err := u.ChangePassword(user.NewPasswordFromHash(newTestPasswordHash))

	if !errors.Is(err, user.ErrPasswordNotSet) {
		t.Errorf("ChangePassword() error = %v, want ErrPasswordNotSet", err)
	}
	if changed != nil {
		t.Errorf("ChangePassword() user = %v, want nil", changed)
	}
	if u.HasPassword() {
		t.Error("receiver changed: HasPassword() = true")
	}
}

func TestSetPassword_setsHashAndKeepsFailuresAndLock(t *testing.T) {
	lockedUntil := lockTestNow.Add(time.Minute)
	// Restore accepts these values for a passwordless account, so the test
	// can tell "kept" from "reset to the initial values".
	u := restorePasswordlessUser(t, 2, &lockedUntil)

	set, err := u.SetPassword(user.NewPasswordFromHash(newTestPasswordHash))
	if err != nil {
		t.Fatalf("SetPassword() unexpected error: %v", err)
	}

	if set.PasswordHash() != newTestPasswordHash {
		t.Errorf("PasswordHash() = %q, want %q", set.PasswordHash(), newTestPasswordHash)
	}
	if !set.HasPassword() {
		t.Error("HasPassword() = false, want true")
	}
	if set.FailedLoginCount() != 2 {
		t.Errorf("FailedLoginCount() = %d, want 2", set.FailedLoginCount())
	}
	if got := set.LockedUntil(); got == nil || !got.Equal(lockedUntil) {
		t.Errorf("LockedUntil() = %v, want %v", got, lockedUntil)
	}
	if u.HasPassword() {
		t.Error("receiver changed: HasPassword() = true")
	}
}

func TestSetPassword_withPasswordReturnsErrPasswordAlreadySet(t *testing.T) {
	u := restoreUser(t, 0, nil)

	set, err := u.SetPassword(user.NewPasswordFromHash(newTestPasswordHash))

	if !errors.Is(err, user.ErrPasswordAlreadySet) {
		t.Errorf("SetPassword() error = %v, want ErrPasswordAlreadySet", err)
	}
	if set != nil {
		t.Errorf("SetPassword() user = %v, want nil", set)
	}
	if u.PasswordHash() != testPasswordHash {
		t.Errorf("receiver changed: PasswordHash() = %q", u.PasswordHash())
	}
}

func TestChangeEmail_replacesEmailOnly(t *testing.T) {
	u := restoreUser(t, 1, nil)
	newEmail, err := user.NewEmail("new@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}

	changed := u.ChangeEmail(newEmail)

	if changed.Email() != newEmail {
		t.Errorf("Email() = %v, want %v", changed.Email(), newEmail)
	}
	if changed.ID() != u.ID() || changed.PasswordHash() != u.PasswordHash() || changed.FailedLoginCount() != 1 {
		t.Errorf("other fields changed: id=%v hash=%q count=%d",
			changed.ID(), changed.PasswordHash(), changed.FailedLoginCount())
	}
	if u.Email() != "test@example.com" {
		t.Errorf("receiver changed: Email() = %v", u.Email())
	}
}

func TestAccountManagementErrors_areDistinct(t *testing.T) {
	if errors.Is(user.ErrPasswordNotSet, user.ErrPasswordAlreadySet) {
		t.Error("ErrPasswordNotSet and ErrPasswordAlreadySet must be distinct")
	}
}
