package sso_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

var (
	linkNow       = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	linkToken     = ssolinkrequest.NewToken("plain-link-token")
	errLinkDBFail = errors.New("db failure")
)

type fakeLinkQueryService struct {
	byHash map[ssolinkrequest.TokenHash]sso.CurrentLinkReadModel
	err    error
}

func (f fakeLinkQueryService) FindByTokenHash(
	_ context.Context, h ssolinkrequest.TokenHash,
) (sso.CurrentLinkReadModel, error) {
	if f.err != nil {
		return sso.CurrentLinkReadModel{}, f.err
	}
	m, ok := f.byHash[h]
	if !ok {
		return sso.CurrentLinkReadModel{}, ssolinkrequest.ErrSSOLinkRequestNotFound
	}
	return m, nil
}

func linkQueryServiceWith(m sso.CurrentLinkReadModel) fakeLinkQueryService {
	return fakeLinkQueryService{byHash: map[ssolinkrequest.TokenHash]sso.CurrentLinkReadModel{linkToken.Hash(): m}}
}

func TestGetCurrentLinkQuery_Execute_Valid_ReturnsEmail(t *testing.T) {
	qs := linkQueryServiceWith(sso.CurrentLinkReadModel{
		Email: cbAliceEmail, ExpiresAt: linkNow.Add(time.Second),
	})

	q := sso.NewGetCurrentLinkQuery(qs, testutil.FixedClock{Time: linkNow})
	out, err := q.Execute(context.Background(), linkToken)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Email != user.Email(cbAliceEmail) {
		t.Errorf("Email = %q, want alice@example.com", out.Email)
	}
	if out.TwoFactorEnabled {
		t.Error("TwoFactorEnabled = true, want false")
	}
}

func TestGetCurrentLinkQuery_Execute_TwoFactorEnabled_ReturnsTrue(t *testing.T) {
	qs := linkQueryServiceWith(sso.CurrentLinkReadModel{
		Email: cbAliceEmail, ExpiresAt: linkNow.Add(time.Second), TwoFactorEnabled: true,
	})

	q := sso.NewGetCurrentLinkQuery(qs, testutil.FixedClock{Time: linkNow})
	out, err := q.Execute(context.Background(), linkToken)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !out.TwoFactorEnabled {
		t.Error("TwoFactorEnabled = false, want true")
	}
}

func TestGetCurrentLinkQuery_Execute_ExpiresNow_ReturnsExpired(t *testing.T) {
	qs := linkQueryServiceWith(sso.CurrentLinkReadModel{Email: cbAliceEmail, ExpiresAt: linkNow})

	q := sso.NewGetCurrentLinkQuery(qs, testutil.FixedClock{Time: linkNow})
	_, err := q.Execute(context.Background(), linkToken)
	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestExpired) {
		t.Errorf("expected ErrSSOLinkRequestExpired, got %v", err)
	}
}

func TestGetCurrentLinkQuery_Execute_NotFound_ReturnsNotFound(t *testing.T) {
	q := sso.NewGetCurrentLinkQuery(fakeLinkQueryService{}, testutil.FixedClock{Time: linkNow})
	_, err := q.Execute(context.Background(), linkToken)
	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		t.Errorf("expected ErrSSOLinkRequestNotFound, got %v", err)
	}
}

func TestGetCurrentLinkQuery_Execute_QueryError_Propagates(t *testing.T) {
	q := sso.NewGetCurrentLinkQuery(fakeLinkQueryService{err: errLinkDBFail}, testutil.FixedClock{Time: linkNow})
	_, err := q.Execute(context.Background(), linkToken)
	if !errors.Is(err, errLinkDBFail) {
		t.Errorf("expected wrapped db error, got %v", err)
	}
}
