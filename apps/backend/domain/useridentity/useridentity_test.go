package useridentity_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
)

const (
	testProvider = "mock"
	testSubject  = "sub-1"
)

func TestNew_setsFields(t *testing.T) {
	userID := uuid.New()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	got, err := useridentity.New(userID, testProvider, testSubject, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.ID() == uuid.Nil {
		t.Error("ID() is nil, want a generated ID")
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
	if !got.CreatedAt().Equal(now) {
		t.Errorf("CreatedAt() = %v, want %v", got.CreatedAt(), now)
	}
}

func TestNew_rejectsEmptyProviderOrSubject(t *testing.T) {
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
			if _, err := useridentity.New(uuid.New(), tt.provider, tt.subject, time.Now()); err == nil {
				t.Fatal("expected an error, got nil")
			}
		})
	}
}

func TestRestore_keepsStoredFields(t *testing.T) {
	p := useridentity.RestoreParams{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		Provider:  testProvider,
		Subject:   testSubject,
		CreatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
	}

	got := useridentity.Restore(p)

	if got.ID() != p.ID || got.UserID() != p.UserID || got.Provider() != p.Provider ||
		got.Subject() != p.Subject || !got.CreatedAt().Equal(p.CreatedAt) {
		t.Errorf("Restore() = {%v %v %q %q %v}, want %+v",
			got.ID(), got.UserID(), got.Provider(), got.Subject(), got.CreatedAt(), p)
	}
}

func TestErrors_areDomainErrorsWithStableCodes(t *testing.T) {
	tests := []struct {
		err  error
		code string
	}{
		{err: useridentity.ErrUserIdentityNotFound, code: "USER_IDENTITY_NOT_FOUND"},
		{err: useridentity.ErrIdentityAlreadyLinked, code: "IDENTITY_ALREADY_LINKED"},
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
