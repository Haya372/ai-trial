package emailchangerequest_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

var baseTime = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func TestIssue_setsFieldsAndExpiresTwentyFourHoursLater(t *testing.T) {
	userID := uuid.New()

	got, token, err := emailchangerequest.Issue(userID, "new@example.com", baseTime)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.ID() == uuid.Nil {
		t.Error("ID() is nil, want a generated ID")
	}
	if got.UserID() != userID {
		t.Errorf("UserID() = %v, want %v", got.UserID(), userID)
	}
	if got.NewEmail() != user.Email("new@example.com") {
		t.Errorf("NewEmail() = %q, want %q", got.NewEmail(), "new@example.com")
	}
	if !got.CreatedAt().Equal(baseTime) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), baseTime)
	}
	if want := baseTime.Add(24 * time.Hour); !got.ExpiresAt().Equal(want) {
		t.Errorf("ExpiresAt() = %v, want %v", got.ExpiresAt(), want)
	}
	if got.TokenHash() != token.Hash() {
		t.Errorf("TokenHash() = %q, want the hash of the returned token", got.TokenHash().String())
	}
	if token.String() == "" {
		t.Error("Issue() returned an empty plaintext token")
	}
}

func TestIssue_trimsSurroundingWhitespaceFromNewEmail(t *testing.T) {
	got, _, err := emailchangerequest.Issue(uuid.New(), " \tnew@example.com\n ", baseTime)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.NewEmail() != user.Email("new@example.com") {
		t.Errorf("NewEmail() = %q, want %q", got.NewEmail(), "new@example.com")
	}
}

func TestIssue_rejectsInvalidNewEmail(t *testing.T) {
	const badAddress = "not-an-address"

	got, _, err := emailchangerequest.Issue(uuid.New(), badAddress, baseTime)

	if !errors.Is(err, user.ErrInvalidEmail) {
		t.Fatalf("Issue() error = %v, want user.ErrInvalidEmail", err)
	}
	if got != nil {
		t.Errorf("Issue() returned a request with an error: %v", got)
	}
	if strings.Contains(err.Error(), badAddress) {
		t.Errorf("error %q leaks the address", err)
	}
}

func TestIssue_returnsDifferentTokensEachCall(t *testing.T) {
	_, first, err := emailchangerequest.Issue(uuid.New(), "a@example.com", baseTime)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_, second, err := emailchangerequest.Issue(uuid.New(), "a@example.com", baseTime)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.String() == second.String() {
		t.Fatal("expected two issued tokens to differ")
	}
}

func validRestoreParams() emailchangerequest.RestoreParams {
	return emailchangerequest.RestoreParams{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		TokenHash: emailchangerequest.NewTokenHash("stored-hash"),
		NewEmail:  user.Email("new@example.com"),
		ExpiresAt: baseTime.Add(24 * time.Hour),
		CreatedAt: baseTime,
	}
}

func TestEmailChangeRequest_IsExpired(t *testing.T) {
	p := validRestoreParams()
	r, err := emailchangerequest.Restore(p)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		{name: "before expiry", now: p.ExpiresAt.Add(-time.Nanosecond), want: false},
		{name: "exactly at expiry", now: p.ExpiresAt, want: true},
		{name: "after expiry", now: p.ExpiresAt.Add(time.Nanosecond), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := r.IsExpired(tt.now); got != tt.want {
				t.Errorf("IsExpired(%v) = %v, want %v", tt.now, got, tt.want)
			}
		})
	}
}

func TestRestore_returnsAccessibleFields(t *testing.T) {
	p := validRestoreParams()

	got, err := emailchangerequest.Restore(p)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.ID() != p.ID {
		t.Errorf("ID() = %v, want %v", got.ID(), p.ID)
	}
	if got.UserID() != p.UserID {
		t.Errorf("UserID() = %v, want %v", got.UserID(), p.UserID)
	}
	if got.TokenHash() != p.TokenHash {
		t.Errorf("TokenHash() = %q, want %q", got.TokenHash().String(), p.TokenHash.String())
	}
	if got.NewEmail() != p.NewEmail {
		t.Errorf("NewEmail() = %q, want %q", got.NewEmail(), p.NewEmail)
	}
	if !got.ExpiresAt().Equal(p.ExpiresAt) {
		t.Errorf("ExpiresAt() = %v, want %v", got.ExpiresAt(), p.ExpiresAt)
	}
	if !got.CreatedAt().Equal(p.CreatedAt) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), p.CreatedAt)
	}
}

// A stored row breaking the invariant is data corruption, not bad client
// input, so it must surface as an internal error rather than a
// ValidationError or DomainError that handlers map to 4xx.
func TestRestore_rejectsBrokenRowsAsInternalError(t *testing.T) {
	const secretHash = "secret-stored-hash"
	const badAddress = "not-an-address"

	tests := []struct {
		name   string
		modify func(p *emailchangerequest.RestoreParams)
	}{
		{name: "expires_at equals created_at", modify: func(p *emailchangerequest.RestoreParams) {
			p.ExpiresAt = p.CreatedAt
		}},
		{name: "expires_at before created_at", modify: func(p *emailchangerequest.RestoreParams) {
			p.ExpiresAt = p.CreatedAt.Add(-time.Minute)
		}},
		{name: "invalid new email", modify: func(p *emailchangerequest.RestoreParams) {
			p.NewEmail = user.Email(badAddress)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validRestoreParams()
			p.TokenHash = emailchangerequest.NewTokenHash(secretHash)
			tt.modify(&p)

			_, err := emailchangerequest.Restore(p)

			if err == nil {
				t.Fatal("Restore() error = nil, want an error")
			}
			if _, ok := errors.AsType[*domain.ValidationError](err); ok {
				t.Errorf("Restore() error = %v, must not be a *domain.ValidationError", err)
			}
			if _, ok := errors.AsType[*domain.DomainError](err); ok {
				t.Errorf("Restore() error = %v, must not be a *domain.DomainError", err)
			}
			if !strings.Contains(err.Error(), p.ID.String()) {
				t.Errorf("error message %q should contain the request ID for diagnosis", err.Error())
			}
			if msg := err.Error(); strings.Contains(msg, secretHash) || strings.Contains(msg, badAddress) {
				t.Errorf("error message %q must not contain the token hash or the address", msg)
			}
		})
	}
}

func TestErrors_haveStableCodes(t *testing.T) {
	tests := []struct {
		err  error
		code string
	}{
		{err: emailchangerequest.ErrEmailChangeRequestNotFound, code: "EMAIL_CHANGE_REQUEST_NOT_FOUND"},
		{err: emailchangerequest.ErrEmailChangeRequestExpired, code: "EMAIL_CHANGE_REQUEST_EXPIRED"},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			de, ok := errors.AsType[*domain.DomainError](tt.err)
			if !ok {
				t.Fatalf("error %v is not a *domain.DomainError", tt.err)
			}
			if de.Code() != tt.code {
				t.Errorf("Code() = %q, want %q", de.Code(), tt.code)
			}
		})
	}
}
