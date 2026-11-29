package passwordresettoken_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
)

func TestIssue_setsFieldsAndExpiresThirtyMinutesLater(t *testing.T) {
	userID := uuid.New()
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

	got, token, err := passwordresettoken.Issue(userID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.ID() == uuid.Nil {
		t.Error("ID() is nil, want a generated ID")
	}
	if got.UserID() != userID {
		t.Errorf("UserID() = %v, want %v", got.UserID(), userID)
	}
	if !got.CreatedAt().Equal(now) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), now)
	}
	if want := now.Add(30 * time.Minute); !got.ExpiresAt().Equal(want) {
		t.Errorf("ExpiresAt() = %v, want %v", got.ExpiresAt(), want)
	}
	if got.TokenHash() != token.Hash() {
		t.Errorf("TokenHash() = %q, want the hash of the returned token", got.TokenHash().String())
	}
	if token.String() == "" {
		t.Error("Issue() returned an empty plaintext token")
	}
}

func TestIssue_returnsDifferentTokensEachCall(t *testing.T) {
	now := time.Now()
	_, first, err := passwordresettoken.Issue(uuid.New(), now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_, second, err := passwordresettoken.Issue(uuid.New(), now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.String() == second.String() {
		t.Fatal("expected two issued tokens to differ")
	}
}

func TestPasswordResetToken_IsExpired(t *testing.T) {
	createdAt := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	expiresAt := createdAt.Add(30 * time.Minute)
	prt, err := passwordresettoken.Restore(passwordresettoken.RestoreParams{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		TokenHash: passwordresettoken.NewTokenHash("hash"),
		ExpiresAt: expiresAt,
		CreatedAt: createdAt,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		{name: "before expiry", now: expiresAt.Add(-time.Nanosecond), want: false},
		{name: "exactly at expiry", now: expiresAt, want: true},
		{name: "after expiry", now: expiresAt.Add(time.Nanosecond), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := prt.IsExpired(tt.now); got != tt.want {
				t.Errorf("IsExpired(%v) = %v, want %v", tt.now, got, tt.want)
			}
		})
	}
}

func TestRestore_returnsAccessibleFields(t *testing.T) {
	params := passwordresettoken.RestoreParams{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		TokenHash: passwordresettoken.NewTokenHash("stored-hash"),
		ExpiresAt: time.Date(2026, 11, 29, 10, 30, 0, 0, time.UTC),
		CreatedAt: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
	}

	got, err := passwordresettoken.Restore(params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.ID() != params.ID {
		t.Errorf("ID() = %v, want %v", got.ID(), params.ID)
	}
	if got.UserID() != params.UserID {
		t.Errorf("UserID() = %v, want %v", got.UserID(), params.UserID)
	}
	if got.TokenHash() != params.TokenHash {
		t.Errorf("TokenHash() = %q, want %q", got.TokenHash().String(), params.TokenHash.String())
	}
	if !got.ExpiresAt().Equal(params.ExpiresAt) {
		t.Errorf("ExpiresAt() = %v, want %v", got.ExpiresAt(), params.ExpiresAt)
	}
	if !got.CreatedAt().Equal(params.CreatedAt) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), params.CreatedAt)
	}
}

// A stored row breaking the invariant is data corruption, not bad client
// input, so it must surface as an internal error rather than a
// ValidationError or DomainError that handlers map to 4xx.
func TestRestore_rejectsExpiresAtNotAfterCreatedAtAsInternalError(t *testing.T) {
	createdAt := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	const secretHash = "secret-stored-hash"

	for _, expiresAt := range []time.Time{createdAt, createdAt.Add(-time.Minute)} {
		t.Run(expiresAt.String(), func(t *testing.T) {
			id := uuid.New()
			_, err := passwordresettoken.Restore(passwordresettoken.RestoreParams{
				ID:        id,
				UserID:    uuid.New(),
				TokenHash: passwordresettoken.NewTokenHash(secretHash),
				ExpiresAt: expiresAt,
				CreatedAt: createdAt,
			})

			if err == nil {
				t.Fatal("Restore() error = nil, want an error")
			}
			if _, ok := errors.AsType[*domain.ValidationError](err); ok {
				t.Errorf("Restore() error = %v, must not be a *domain.ValidationError", err)
			}
			if _, ok := errors.AsType[*domain.DomainError](err); ok {
				t.Errorf("Restore() error = %v, must not be a *domain.DomainError", err)
			}
			if !strings.Contains(err.Error(), id.String()) {
				t.Errorf("error message %q should contain the token ID for diagnosis", err.Error())
			}
			if strings.Contains(err.Error(), secretHash) {
				t.Errorf("error message %q must not contain the token hash", err.Error())
			}
		})
	}
}

func TestErrors_haveStableCodes(t *testing.T) {
	tests := []struct {
		err  error
		code string
	}{
		{err: passwordresettoken.ErrPasswordResetTokenNotFound, code: "PASSWORD_RESET_TOKEN_NOT_FOUND"},
		{err: passwordresettoken.ErrPasswordResetTokenExpired, code: "PASSWORD_RESET_TOKEN_EXPIRED"},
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
