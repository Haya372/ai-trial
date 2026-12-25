//go:build integration

package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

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
