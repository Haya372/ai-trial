package ssoauthorization_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
)

const testProvider = "mock"

// validVerifier is 43 characters, the shortest code_verifier RFC 7636 allows.
const validVerifier = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJ0123-._"

func TestIssue_setsFieldsAndExpiresTenMinutesLater(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	got, state, err := ssoauthorization.Issue(testProvider, validVerifier, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.StateHash() != state.Hash() {
		t.Errorf("StateHash() = %q, want the hash of the returned state", got.StateHash().String())
	}
	if got.Provider() != testProvider {
		t.Errorf("Provider() = %q, want %q", got.Provider(), testProvider)
	}
	if got.CodeVerifier() != validVerifier {
		t.Errorf("CodeVerifier() = %q, want %q", got.CodeVerifier(), validVerifier)
	}
	if !got.CreatedAt().Equal(now) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), now)
	}
	if want := now.Add(10 * time.Minute); !got.ExpiresAt().Equal(want) {
		t.Errorf("ExpiresAt() = %v, want %v", got.ExpiresAt(), want)
	}
}

func TestIssue_generatesRandomStateAndNonce(t *testing.T) {
	now := time.Now()
	first, firstState, err := ssoauthorization.Issue(testProvider, validVerifier, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	second, secondState, err := ssoauthorization.Issue(testProvider, validVerifier, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if firstState.String() == secondState.String() {
		t.Error("expected two issued states to differ")
	}
	if first.Nonce() == second.Nonce() {
		t.Error("expected two issued nonces to differ")
	}
	raw, err := base64.RawURLEncoding.DecodeString(first.Nonce())
	if err != nil {
		t.Fatalf("nonce is not unpadded base64url: %v", err)
	}
	if len(raw) != 32 {
		t.Errorf("decoded nonce length = %d bytes, want 32", len(raw))
	}
}

func TestIssue_rejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name         string
		provider     string
		codeVerifier string
	}{
		{name: "empty provider", provider: "", codeVerifier: validVerifier},
		{name: "verifier of 42 characters", provider: testProvider, codeVerifier: validVerifier[:42]},
		{name: "verifier of 129 characters", provider: testProvider, codeVerifier: strings.Repeat("a", 129)},
		{name: "verifier with a character outside RFC 7636", provider: testProvider, codeVerifier: validVerifier[:42] + "+"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := ssoauthorization.Issue(tt.provider, tt.codeVerifier, time.Now())
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if tt.codeVerifier != "" && strings.Contains(err.Error(), tt.codeVerifier) {
				t.Errorf("error %q must not contain the code_verifier", err.Error())
			}
		})
	}
}

func TestIssue_acceptsVerifierLengthBounds(t *testing.T) {
	for _, n := range []int{43, 128} {
		if _, _, err := ssoauthorization.Issue(testProvider, strings.Repeat("a", n), time.Now()); err != nil {
			t.Errorf("length %d: unexpected error: %v", n, err)
		}
	}
}

func restore(t *testing.T, provider string, createdAt time.Time) ssoauthorization.SSOAuthorization {
	t.Helper()
	a, err := ssoauthorization.Restore(ssoauthorization.RestoreParams{
		StateHash:    ssoauthorization.NewStateHash("hash"),
		Provider:     provider,
		CodeVerifier: validVerifier,
		Nonce:        "nonce",
		Purpose:      ssoauthorization.PurposeLogin,
		ExpiresAt:    createdAt.Add(10 * time.Minute),
		CreatedAt:    createdAt,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return a
}

func TestSSOAuthorization_IsExpired(t *testing.T) {
	createdAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	expiresAt := createdAt.Add(10 * time.Minute)
	a := restore(t, testProvider, createdAt)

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
			if got := a.IsExpired(tt.now); got != tt.want {
				t.Errorf("IsExpired(%v) = %v, want %v", tt.now, got, tt.want)
			}
		})
	}
}

func TestSSOAuthorization_Verify(t *testing.T) {
	createdAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	expiresAt := createdAt.Add(10 * time.Minute)
	a := restore(t, testProvider, createdAt)

	tests := []struct {
		name     string
		provider string
		now      time.Time
		wantErr  error
	}{
		{name: "same provider before expiry", provider: testProvider, now: expiresAt.Add(-time.Nanosecond), wantErr: nil},
		{
			name: "exactly at expiry", provider: testProvider, now: expiresAt,
			wantErr: ssoauthorization.ErrSSOAuthorizationExpired,
		},
		{
			name: "other provider", provider: "other", now: createdAt,
			wantErr: ssoauthorization.ErrSSOAuthorizationProviderMismatch,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := a.Verify(tt.provider, tt.now)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Verify() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestRestore_rejectsExpiresAtNotAfterCreatedAt(t *testing.T) {
	createdAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	_, err := ssoauthorization.Restore(ssoauthorization.RestoreParams{
		StateHash:    ssoauthorization.NewStateHash("secret-hash"),
		Provider:     testProvider,
		CodeVerifier: validVerifier,
		Nonce:        "secret-nonce",
		Purpose:      ssoauthorization.PurposeLogin,
		ExpiresAt:    createdAt,
		CreatedAt:    createdAt,
	})
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	for _, secret := range []string{"secret-hash", "secret-nonce", validVerifier} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error %q must not contain %q", err.Error(), secret)
		}
	}
}

func TestErrors_areDomainErrorsWithStableCodes(t *testing.T) {
	tests := []struct {
		err  error
		code string
	}{
		{err: ssoauthorization.ErrSSOAuthorizationNotFound, code: "SSO_AUTHORIZATION_NOT_FOUND"},
		{err: ssoauthorization.ErrSSOAuthorizationExpired, code: "SSO_AUTHORIZATION_EXPIRED"},
		{err: ssoauthorization.ErrSSOAuthorizationProviderMismatch, code: "SSO_AUTHORIZATION_PROVIDER_MISMATCH"},
	}
	for _, tt := range tests {
		var de *domain.DomainError
		if !errors.As(tt.err, &de) {
			t.Errorf("%v is not a *domain.DomainError", tt.err)
			continue
		}
		if de.Code() != tt.code {
			t.Errorf("Code() = %q, want %q", de.Code(), tt.code)
		}
	}
}
