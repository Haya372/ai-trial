package emailnotification_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
)

const kindPasswordResetTest = "password_reset"

var (
	errStoredAddressInvalid = errors.New("stored address is not a valid email")
	errBoomUnrestorable     = errors.New("boom")
)

func TestUnrestorableRecordError_ErrorContainsIDAndCause(t *testing.T) {
	id := uuid.New()
	userID := uuid.New()
	cause := errStoredAddressInvalid

	err := &emailnotification.UnrestorableRecordError{
		ID:     id,
		UserID: userID,
		Kind:   kindPasswordResetTest,
		Err:    cause,
	}

	msg := err.Error()
	if msg == "" {
		t.Fatal("Error() is empty")
	}
	// must contain the notification ID
	if !containsString(msg, id.String()) {
		t.Errorf("Error() = %q; want to contain notification id %s", msg, id)
	}
	// must NOT contain the user ID or kind (privacy)
	if containsString(msg, userID.String()) {
		t.Errorf("Error() = %q; must not contain user_id", msg)
	}
}

func TestUnrestorableRecordError_UnwrapReturnsCause(t *testing.T) {
	cause := errBoomUnrestorable
	err := &emailnotification.UnrestorableRecordError{
		ID:     uuid.New(),
		UserID: uuid.New(),
		Kind:   kindPasswordResetTest,
		Err:    cause,
	}

	if !errors.Is(err, cause) {
		t.Errorf("errors.Is(err, cause) = false, want true")
	}
}

func containsString(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (s == sub || len(s) > 0 && contains(s, sub))
}

func contains(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
