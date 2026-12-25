package account_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/usecase/account"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

var (
	testNow      = time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	errDBFailure = errors.New("db failure")
)

type stubQueryService struct {
	fn func(context.Context, uuid.UUID) (account.AccountReadModel, error)
}

func (s *stubQueryService) FindByUserID(ctx context.Context, userID uuid.UUID) (account.AccountReadModel, error) {
	return s.fn(ctx, userID)
}

func TestGetAccountQuery_Execute_ReturnsAccountOfSessionUser(t *testing.T) {
	sess := sessiontest.New(t, uuid.New(), uuid.New(), session.ExpiresAt(testNow))
	want := account.AccountReadModel{
		ID:          sess.UserID(),
		Email:       "alice@example.com",
		DisplayName: "Alice",
		HasPassword: true,
		Identities:  []account.IdentityReadModel{{Provider: "mock", LinkedAt: testNow}},
		TwoFactor:   &account.TwoFactorReadModel{EnabledAt: testNow, RecoveryCodeRemaining: 10},
	}
	qs := &stubQueryService{fn: func(_ context.Context, userID uuid.UUID) (account.AccountReadModel, error) {
		if userID != sess.UserID() {
			t.Errorf("userID = %v, want %v", userID, sess.UserID())
		}
		return want, nil
	}}

	got, err := account.NewGetAccountQuery(qs, testutil.FixedClock{Time: testNow}).Execute(t.Context(), sess)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(got.Account, want) {
		t.Errorf("Account = %+v, want %+v", got.Account, want)
	}
}

func TestGetAccountQuery_Execute_ReauthenticatedUntil(t *testing.T) {
	end := testNow.Add(session.ReauthenticationWindow)
	notReauthenticated := sessiontest.New(t, uuid.New(), uuid.New(), session.ExpiresAt(testNow))
	reauthenticated := notReauthenticated.MarkReauthenticated(testNow)

	cases := []struct {
		name string
		sess session.Session
		now  time.Time
		want *time.Time
	}{
		{"not reauthenticated", notReauthenticated, testNow, nil},
		{"within the window", reauthenticated, end.Add(-time.Nanosecond), &end},
		{"expired", reauthenticated, end, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			qs := &stubQueryService{fn: func(context.Context, uuid.UUID) (account.AccountReadModel, error) {
				return account.AccountReadModel{}, nil
			}}
			got, err := account.NewGetAccountQuery(qs, testutil.FixedClock{Time: tc.now}).Execute(t.Context(), tc.sess)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got.ReauthenticatedUntil, tc.want) {
				t.Errorf("ReauthenticatedUntil = %v, want %v", got.ReauthenticatedUntil, tc.want)
			}
		})
	}
}

func TestGetAccountQuery_Execute_QueryError(t *testing.T) {
	qs := &stubQueryService{fn: func(context.Context, uuid.UUID) (account.AccountReadModel, error) {
		return account.AccountReadModel{}, errDBFailure
	}}
	sess := sessiontest.New(t, uuid.New(), uuid.New(), session.ExpiresAt(testNow))

	_, err := account.NewGetAccountQuery(qs, testutil.FixedClock{Time: testNow}).Execute(t.Context(), sess)
	if !errors.Is(err, errDBFailure) {
		t.Errorf("error = %v, want wrapped errDBFailure", err)
	}
}

func TestGetAccountQuery_Execute_SessionIssuedVia(t *testing.T) {
	for _, issuedVia := range []session.IssuedVia{session.IssuedViaPassword, session.IssuedViaSSO} {
		t.Run(string(issuedVia), func(t *testing.T) {
			sess, err := session.New(uuid.New(), uuid.New(), session.ExpiresAt(testNow), issuedVia)
			if err != nil {
				t.Fatalf("session.New: %v", err)
			}
			qs := &stubQueryService{fn: func(context.Context, uuid.UUID) (account.AccountReadModel, error) {
				return account.AccountReadModel{}, nil
			}}

			got, err := account.NewGetAccountQuery(qs, testutil.FixedClock{Time: testNow}).Execute(t.Context(), sess)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.SessionIssuedVia != issuedVia {
				t.Errorf("SessionIssuedVia = %q, want %q", got.SessionIssuedVia, issuedVia)
			}
		})
	}
}
