package ssolinkrequest_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

const (
	testProvider = "mock"
	testSubject  = "sub-1"
	testEmail    = "alice@example.com"
)

func TestIssue_setsFieldsAndExpiresTenMinutesLater(t *testing.T) {
	userID := uuid.New()
	email := user.Email(testEmail)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	got, token, err := ssolinkrequest.Issue(ssolinkrequest.IssueParams{
		UserID:   userID,
		Provider: testProvider,
		Subject:  testSubject,
		Email:    email,
	}, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.TokenHash() != token.Hash() {
		t.Errorf("TokenHash() = %q, want the hash of the returned token", got.TokenHash().String())
	}
	if got.UserID() != userID {
		t.Errorf("UserID() = %v, want %v", got.UserID(), userID)
	}
	if got.Provider() != testProvider {
		t.Errorf("Provider() = %q, want %q", got.Provider(), testProvider)
	}
	if got.Subject() != testSubject {
		t.Errorf("Subject() = %q, want %q", got.Subject(), testSubject)
	}
	if got.Email() != email {
		t.Errorf("Email() = %q, want %q", got.Email(), email)
	}
	if !got.CreatedAt().Equal(now) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), now)
	}
	if want := now.Add(10 * time.Minute); !got.ExpiresAt().Equal(want) {
		t.Errorf("ExpiresAt() = %v, want %v", got.ExpiresAt(), want)
	}
}

func TestIssue_returnsDifferentTokensEachCall(t *testing.T) {
	p := ssolinkrequest.IssueParams{UserID: uuid.New(), Provider: testProvider, Subject: testSubject, Email: testEmail}
	_, first, err := ssolinkrequest.Issue(p, time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_, second, err := ssolinkrequest.Issue(p, time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.String() == second.String() {
		t.Fatal("expected two issued tokens to differ")
	}
}

func TestIssue_rejectsEmptyProviderOrSubject(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		subject  string
	}{
		{name: "empty provider", provider: "", subject: testSubject},
		{name: "empty subject", provider: testProvider, subject: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := ssolinkrequest.Issue(ssolinkrequest.IssueParams{
				UserID: uuid.New(), Provider: tt.provider, Subject: tt.subject, Email: testEmail,
			}, time.Now())
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
		})
	}
}

func TestSSOLinkRequest_IsExpired(t *testing.T) {
	createdAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	expiresAt := createdAt.Add(10 * time.Minute)
	r, err := ssolinkrequest.Restore(ssolinkrequest.RestoreParams{
		TokenHash: ssolinkrequest.NewTokenHash("hash"),
		UserID:    uuid.New(),
		Provider:  testProvider,
		Subject:   testSubject,
		Email:     testEmail,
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
			if got := r.IsExpired(tt.now); got != tt.want {
				t.Errorf("IsExpired(%v) = %v, want %v", tt.now, got, tt.want)
			}
		})
	}
}

func TestRestore_rejectsExpiresAtNotAfterCreatedAt(t *testing.T) {
	createdAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	_, err := ssolinkrequest.Restore(ssolinkrequest.RestoreParams{
		TokenHash: ssolinkrequest.NewTokenHash("secret-hash"),
		UserID:    uuid.New(),
		Provider:  testProvider,
		Subject:   testSubject,
		Email:     testEmail,
		ExpiresAt: createdAt,
		CreatedAt: createdAt,
	})
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	if strings.Contains(err.Error(), "secret-hash") {
		t.Errorf("error %q must not contain the token hash", err.Error())
	}
}

func TestErrors_areDomainErrorsWithStableCodes(t *testing.T) {
	tests := []struct {
		err  error
		code string
	}{
		{err: ssolinkrequest.ErrSSOLinkRequestNotFound, code: "SSO_LINK_REQUEST_NOT_FOUND"},
		{err: ssolinkrequest.ErrSSOLinkRequestExpired, code: "SSO_LINK_REQUEST_EXPIRED"},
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
