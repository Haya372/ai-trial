package ssoauthorization_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
)

func TestPurpose_valuesMatchSpec(t *testing.T) {
	if ssoauthorization.PurposeLogin != "login" {
		t.Errorf("PurposeLogin = %q, want %q", ssoauthorization.PurposeLogin, "login")
	}
	if ssoauthorization.PurposeReauth != "reauth" {
		t.Errorf("PurposeReauth = %q, want %q", ssoauthorization.PurposeReauth, "reauth")
	}
}

func TestIssue_createsLoginRequestWithoutUserID(t *testing.T) {
	got, _, err := ssoauthorization.Issue(testProvider, validVerifier, time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.Purpose() != ssoauthorization.PurposeLogin {
		t.Errorf("Purpose() = %q, want %q", got.Purpose(), ssoauthorization.PurposeLogin)
	}
	if id, ok := got.UserID(); ok || id != uuid.Nil {
		t.Errorf("UserID() = (%v, %v), want no user ID", id, ok)
	}
}

func TestIssueForReauth_createsReauthRequestForUser(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	userID := uuid.New()

	got, state, err := ssoauthorization.IssueForReauth(testProvider, validVerifier, userID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.Purpose() != ssoauthorization.PurposeReauth {
		t.Errorf("Purpose() = %q, want %q", got.Purpose(), ssoauthorization.PurposeReauth)
	}
	if id, ok := got.UserID(); !ok || id != userID {
		t.Errorf("UserID() = (%v, %v), want (%v, true)", id, ok, userID)
	}
	if got.StateHash() != state.Hash() {
		t.Error("StateHash() is not the hash of the returned state")
	}
	if got.Provider() != testProvider {
		t.Errorf("Provider() = %q, want %q", got.Provider(), testProvider)
	}
	if got.CodeVerifier() != validVerifier {
		t.Errorf("CodeVerifier() = %q, want %q", got.CodeVerifier(), validVerifier)
	}
	if got.Nonce() == "" {
		t.Error("Nonce() is empty")
	}
	if !got.CreatedAt().Equal(now) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), now)
	}
	if want := now.Add(ssoauthorization.ExpiryDuration); !got.ExpiresAt().Equal(want) {
		t.Errorf("ExpiresAt() = %v, want %v", got.ExpiresAt(), want)
	}
}

func TestIssueForReauth_rejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name         string
		provider     string
		codeVerifier string
		userID       uuid.UUID
	}{
		{name: "nil user ID", provider: testProvider, codeVerifier: validVerifier, userID: uuid.Nil},
		{name: "empty provider", provider: "", codeVerifier: validVerifier, userID: uuid.New()},
		{name: "short verifier", provider: testProvider, codeVerifier: validVerifier[:42], userID: uuid.New()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := ssoauthorization.IssueForReauth(tt.provider, tt.codeVerifier, tt.userID, time.Now())
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if strings.Contains(err.Error(), tt.codeVerifier) {
				t.Errorf("error %q must not contain the code_verifier", err.Error())
			}
		})
	}
}

func TestRestore_keepsPurposeAndUserIDConsistent(t *testing.T) {
	userID := uuid.New()
	nilID := uuid.Nil
	tests := []struct {
		name    string
		purpose ssoauthorization.Purpose
		userID  *uuid.UUID
		wantErr bool
	}{
		{name: "login without user ID", purpose: ssoauthorization.PurposeLogin},
		{name: "reauth with user ID", purpose: ssoauthorization.PurposeReauth, userID: &userID},
		{name: "login with user ID", purpose: ssoauthorization.PurposeLogin, userID: &userID, wantErr: true},
		{name: "reauth without user ID", purpose: ssoauthorization.PurposeReauth, wantErr: true},
		{name: "reauth with nil UUID", purpose: ssoauthorization.PurposeReauth, userID: &nilID, wantErr: true},
		{name: "empty purpose", purpose: "", wantErr: true},
		{name: "unknown purpose", purpose: "unsupported", wantErr: true},
		{name: "unknown purpose with user ID", purpose: "unsupported", userID: &userID, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Now()
			got, err := ssoauthorization.Restore(ssoauthorization.RestoreParams{
				StateHash:    ssoauthorization.NewStateHash("hash"),
				Provider:     testProvider,
				CodeVerifier: validVerifier,
				Nonce:        "nonce",
				Purpose:      tt.purpose,
				UserID:       tt.userID,
				ExpiresAt:    now.Add(time.Minute),
				CreatedAt:    now,
			})
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Purpose() != tt.purpose {
				t.Errorf("Purpose() = %q, want %q", got.Purpose(), tt.purpose)
			}
			id, ok := got.UserID()
			if ok != (tt.userID != nil) || (ok && id != *tt.userID) {
				t.Errorf("UserID() = (%v, %v), want %v", id, ok, tt.userID)
			}
		})
	}
}

func TestRestore_callerChangesUserIDLater_keepsTheRestoredUserID(t *testing.T) {
	now := time.Now()
	want := uuid.New()
	userID := want
	a, err := ssoauthorization.Restore(ssoauthorization.RestoreParams{
		StateHash:    ssoauthorization.NewStateHash("hash"),
		Provider:     testProvider,
		CodeVerifier: validVerifier,
		Nonce:        "stored-nonce",
		Purpose:      ssoauthorization.PurposeReauth,
		UserID:       &userID,
		ExpiresAt:    now.Add(time.Minute),
		CreatedAt:    now,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	userID = uuid.New()

	if got, ok := a.UserID(); !ok || got != want {
		t.Errorf("UserID() = (%v, %v), want (%v, true)", got, ok, want)
	}
}
