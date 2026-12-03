package sso_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	ssolinkrequestmock "github.com/Haya372/ai-trial/backend/domain/ssolinkrequest/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

var (
	linkNow       = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	linkToken     = ssolinkrequest.NewToken("plain-link-token")
	errLinkDBFail = errors.New("db failure")
)

func restoreLinkRequest(t *testing.T, email string, expiresAt time.Time) ssolinkrequest.SSOLinkRequest {
	t.Helper()
	r, err := ssolinkrequest.Restore(ssolinkrequest.RestoreParams{
		TokenHash: linkToken.Hash(),
		UserID:    uuid.New(),
		Provider:  "mock",
		Subject:   "sub-1",
		Email:     user.Email(email),
		ExpiresAt: expiresAt,
		CreatedAt: expiresAt.Add(-ssolinkrequest.ExpiryDuration),
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestGetCurrentLinkQuery_Execute_Valid_ReturnsEmail(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := ssolinkrequestmock.NewMockRepository(ctrl)
	repo.EXPECT().FindByTokenHash(gomock.Any(), linkToken.Hash()).
		Return(restoreLinkRequest(t, "alice@example.com", linkNow.Add(time.Second)), nil)

	q := sso.NewGetCurrentLinkQuery(repo, testutil.FixedClock{Time: linkNow})
	out, err := q.Execute(context.Background(), linkToken)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Email != user.Email("alice@example.com") {
		t.Errorf("Email = %q, want alice@example.com", out.Email)
	}
}

func TestGetCurrentLinkQuery_Execute_ExpiresNow_ReturnsExpired(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := ssolinkrequestmock.NewMockRepository(ctrl)
	repo.EXPECT().FindByTokenHash(gomock.Any(), linkToken.Hash()).
		Return(restoreLinkRequest(t, "alice@example.com", linkNow), nil)

	q := sso.NewGetCurrentLinkQuery(repo, testutil.FixedClock{Time: linkNow})
	_, err := q.Execute(context.Background(), linkToken)
	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestExpired) {
		t.Errorf("expected ErrSSOLinkRequestExpired, got %v", err)
	}
}

func TestGetCurrentLinkQuery_Execute_NotFound_ReturnsNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := ssolinkrequestmock.NewMockRepository(ctrl)
	repo.EXPECT().FindByTokenHash(gomock.Any(), linkToken.Hash()).
		Return(nil, ssolinkrequest.ErrSSOLinkRequestNotFound)

	q := sso.NewGetCurrentLinkQuery(repo, testutil.FixedClock{Time: linkNow})
	_, err := q.Execute(context.Background(), linkToken)
	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		t.Errorf("expected ErrSSOLinkRequestNotFound, got %v", err)
	}
}

func TestGetCurrentLinkQuery_Execute_RepoError_Propagates(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := ssolinkrequestmock.NewMockRepository(ctrl)
	repo.EXPECT().FindByTokenHash(gomock.Any(), gomock.Any()).Return(nil, errLinkDBFail)

	q := sso.NewGetCurrentLinkQuery(repo, testutil.FixedClock{Time: linkNow})
	_, err := q.Execute(context.Background(), linkToken)
	if !errors.Is(err, errLinkDBFail) {
		t.Errorf("expected wrapped db error, got %v", err)
	}
}
