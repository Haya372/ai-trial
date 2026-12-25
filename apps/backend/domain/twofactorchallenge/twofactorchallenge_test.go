package twofactorchallenge_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
)

var now = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

func TestIssue_setsFieldsAndExpiresFiveMinutesLater(t *testing.T) {
	userID := uuid.New()

	got, token, err := twofactorchallenge.Issue(userID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.UserID() != userID {
		t.Errorf("UserID() = %v, want %v", got.UserID(), userID)
	}
	if !got.CreatedAt().Equal(now) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), now)
	}
	if want := now.Add(5 * time.Minute); !got.ExpiresAt().Equal(want) {
		t.Errorf("ExpiresAt() = %v, want %v", got.ExpiresAt(), want)
	}
	if token.String() == "" {
		t.Fatal("Issue() returned an empty plaintext token")
	}
	if got.TokenHash() != token.Hash() {
		t.Errorf("TokenHash() = %q, want the hash of the returned token", got.TokenHash().String())
	}
}

func TestIssue_returnsDifferentTokensEachCall(t *testing.T) {
	userID := uuid.New()
	_, first, err := twofactorchallenge.Issue(userID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_, second, err := twofactorchallenge.Issue(userID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.String() == second.String() {
		t.Fatal("expected two issued tokens to differ")
	}
}

func TestTwoFactorChallenge_IsExpired(t *testing.T) {
	c, _, err := twofactorchallenge.Issue(uuid.New(), now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expiresAt := now.Add(5 * time.Minute)

	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		{name: "before expiry", now: expiresAt.Add(-time.Nanosecond), want: false},
		{name: "exactly five minutes", now: expiresAt, want: true},
		{name: "after expiry", now: expiresAt.Add(time.Nanosecond), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := c.IsExpired(tt.now); got != tt.want {
				t.Errorf("IsExpired(%v) = %v, want %v", tt.now, got, tt.want)
			}
		})
	}
}

func TestRestore_returnsAccessibleFields(t *testing.T) {
	params := twofactorchallenge.RestoreParams{
		TokenHash: twofactorchallenge.NewTokenHash("stored-hash"),
		UserID:    uuid.New(),
		ExpiresAt: now.Add(5 * time.Minute),
		CreatedAt: now,
	}

	got, err := twofactorchallenge.Restore(params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.TokenHash() != params.TokenHash {
		t.Errorf("TokenHash() = %q, want %q", got.TokenHash().String(), params.TokenHash.String())
	}
	if got.UserID() != params.UserID {
		t.Errorf("UserID() = %v, want %v", got.UserID(), params.UserID)
	}
	if !got.ExpiresAt().Equal(params.ExpiresAt) {
		t.Errorf("ExpiresAt() = %v, want %v", got.ExpiresAt(), params.ExpiresAt)
	}
	if !got.CreatedAt().Equal(params.CreatedAt) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), params.CreatedAt)
	}
}

// A stored row breaking the invariant is data corruption, not bad client
// input, so it must not be a ValidationError or DomainError that handlers map
// to 4xx.
func TestRestore_rejectsBrokenInvariantsAsInternalError(t *testing.T) {
	const secretHash = "secret-stored-hash"
	tests := []struct {
		name      string
		tokenHash string
		expiresAt time.Time
	}{
		{name: "expires at created at", tokenHash: secretHash, expiresAt: now},
		{name: "expires before created at", tokenHash: secretHash, expiresAt: now.Add(-time.Minute)},
		{name: "empty token hash", tokenHash: "", expiresAt: now.Add(5 * time.Minute)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID := uuid.New()
			_, err := twofactorchallenge.Restore(twofactorchallenge.RestoreParams{
				TokenHash: twofactorchallenge.NewTokenHash(tt.tokenHash),
				UserID:    userID,
				ExpiresAt: tt.expiresAt,
				CreatedAt: now,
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
			if !strings.Contains(err.Error(), userID.String()) {
				t.Errorf("error message %q should contain the user ID for diagnosis", err.Error())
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
		{err: twofactorchallenge.ErrTwoFactorChallengeNotFound, code: "TWO_FACTOR_CHALLENGE_NOT_FOUND"},
		{err: twofactorchallenge.ErrTwoFactorChallengeExpired, code: "TWO_FACTOR_CHALLENGE_EXPIRED"},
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
