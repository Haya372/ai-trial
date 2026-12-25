//go:build integration

package repository_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func TestSSOLinkQueryRepository_FindByTokenHash_TwoFactorDisabled_ReturnsRequest(t *testing.T) {
	setupTest(t)
	linkRepo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	want := createSSOLinkRequest(t, linkRepo, createResetTokenTestUser(t), time.Now())

	got, err := repository.NewSSOLinkQueryRepository(testPool, testTracerProvider).
		FindByTokenHash(context.Background(), want.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if got.Email != want.Email() {
		t.Errorf("Email = %q, want %q", got.Email, want.Email())
	}
	if !got.ExpiresAt.Equal(want.ExpiresAt()) {
		t.Errorf("ExpiresAt = %v, want %v", got.ExpiresAt, want.ExpiresAt())
	}
	if got.TwoFactorEnabled {
		t.Error("TwoFactorEnabled = true, want false")
	}
}

func TestSSOLinkQueryRepository_FindByTokenHash_TwoFactorEnabled_ReturnsTrue(t *testing.T) {
	setupTest(t)
	linkRepo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	createTwoFactor(t, newTwoFactorRepo(), u.ID())
	// u's credential must not mark another user's request.
	other := createResetTokenTestUser(t)
	otherReq := createSSOLinkRequest(t, linkRepo, other, time.Now())
	req := createSSOLinkRequest(t, linkRepo, u, time.Now())

	qs := repository.NewSSOLinkQueryRepository(testPool, testTracerProvider)
	got, err := qs.FindByTokenHash(context.Background(), req.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if !got.TwoFactorEnabled {
		t.Error("TwoFactorEnabled = false, want true")
	}
	gotOther, err := qs.FindByTokenHash(context.Background(), otherReq.TokenHash())
	if err != nil {
		t.Fatalf("find other: %v", err)
	}
	if gotOther.TwoFactorEnabled {
		t.Error("other request TwoFactorEnabled = true, want false")
	}
}

func TestSSOLinkQueryRepository_FindByTokenHash_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	_, err := repository.NewSSOLinkQueryRepository(testPool, testTracerProvider).
		FindByTokenHash(context.Background(), ssolinkrequest.NewToken("missing").Hash())
	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		t.Errorf("expected ErrSSOLinkRequestNotFound, got %v", err)
	}
}

// The error names the user so the corrupt row can be found from the log,
// without the email itself (data-handling-guidelines).
func TestSSOLinkQueryRepository_FindByTokenHash_InvalidStoredEmail_ReturnsErrorWithUserIDWithoutEmail(t *testing.T) {
	setupTest(t)
	u := createResetTokenTestUser(t)
	const storedEmail = "not-an-email"
	tokenHash := ssolinkrequest.NewToken("token").Hash()
	now := time.Now()
	if _, err := testPool.Exec(context.Background(),
		`INSERT INTO sso_link_requests (token_hash, user_id, provider, subject, email, expires_at, created_at)
		 VALUES ($1, $2, 'mock', 'subject', $3, $4, $5)`,
		tokenHash.String(), u.ID(), storedEmail, now.Add(time.Minute), now); err != nil {
		t.Fatalf("insert: %v", err)
	}

	_, err := repository.NewSSOLinkQueryRepository(testPool, testTracerProvider).
		FindByTokenHash(context.Background(), tokenHash)

	if err == nil {
		t.Fatal("expected an error for an invalid stored email")
	}
	if !strings.Contains(err.Error(), u.ID().String()) {
		t.Errorf("error must name the user %s: %v", u.ID(), err)
	}
	if strings.Contains(err.Error(), storedEmail) {
		t.Errorf("error must not contain the stored email: %v", err)
	}
	if de, ok := errors.AsType[*domain.DomainError](err); ok {
		t.Errorf("error must not wrap a domain error, got code %s", de.Code())
	}
}
