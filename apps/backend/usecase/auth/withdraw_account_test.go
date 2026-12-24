package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

type withdrawAccountFixture struct {
	*loginFixture

	cmd  *authuc.WithdrawAccountCommand
	user user.User
	sess session.Session
}

// newWithdrawAccountFixture signs in a user whose session was reauthenticated
// a minute before fixedNow. Its strict mocks fail on any repository call the
// test does not expect.
func newWithdrawAccountFixture(t *testing.T) *withdrawAccountFixture {
	t.Helper()
	f := newLoginFixture(t)
	u := user.NewWithoutPassword(uuid.New(), f.email, "U")
	sess := sessiontest.New(t, uuid.New(), u.ID(), session.ExpiresAt(fixedNow)).
		MarkReauthenticated(fixedNow.Add(-time.Minute))
	return &withdrawAccountFixture{
		loginFixture: f,
		cmd:          authuc.NewWithdrawAccountCommand(f.users, f.sessions, f.tx, testutil.FixedClock{Time: fixedNow}),
		user:         u,
		sess:         sess,
	}
}

// expectLocked also expects the session check that follows a successful row
// lock, finding the session still stored.
func (f *withdrawAccountFixture) expectLocked() {
	gomock.InOrder(
		f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil),
		f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(true, nil),
	)
}

func (f *withdrawAccountFixture) execute() error {
	return f.cmd.Execute(context.Background(), authuc.WithdrawAccountInput{User: f.user, Session: f.sess})
}

func TestWithdrawAccountCommand_Execute_Reauthenticated_DeletesUserUnderLock(t *testing.T) {
	f := newWithdrawAccountFixture(t)
	f.expectLocked()
	f.users.EXPECT().Delete(inTxMatcher{}, f.user.ID()).Return(nil)

	if err := f.execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if f.tx.calls != 1 || f.tx.result != nil {
		t.Errorf("RunInTx calls = %d, result = %v, want one committed transaction", f.tx.calls, f.tx.result)
	}
}

// A user who withdrew on another device is answered as withdrawn, so the
// request is idempotent (SPEC-014). The strict mock fails on Delete.
func TestWithdrawAccountCommand_Execute_UserAlreadyDeleted_Succeeds(t *testing.T) {
	f := newWithdrawAccountFixture(t)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, user.ErrUserNotFound)

	if err := f.execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWithdrawAccountCommand_Execute_NotReauthenticated_ReturnsReauthRequired(t *testing.T) {
	tests := []struct {
		name string
		sess func(f *withdrawAccountFixture) session.Session
	}{
		{caseNeverReauthenticated, func(f *withdrawAccountFixture) session.Session {
			return sessiontest.New(t, f.sess.ID(), f.user.ID(), session.ExpiresAt(fixedNow))
		}},
		{caseExpiredExactlyNow, func(f *withdrawAccountFixture) session.Session {
			return f.sess.MarkReauthenticated(fixedNow.Add(-session.ReauthenticationWindow))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newWithdrawAccountFixture(t)
			f.sess = tt.sess(f)

			err := f.execute()
			if !errors.Is(err, authuc.ErrReauthRequired) {
				t.Fatalf("expected ErrReauthRequired, got %v", err)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx calls = %d, want 0", f.tx.calls)
			}
		})
	}
}

func TestWithdrawAccountCommand_Execute_RepositoryFails_RollsBack(t *testing.T) {
	tests := []struct {
		name   string
		expect func(f *withdrawAccountFixture)
	}{
		{caseRowLockFails, func(f *withdrawAccountFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, errDBFailure)
		}},
		{caseCheckingSessionFails, func(f *withdrawAccountFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
			f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(false, errDBFailure)
		}},
		{"deleting the user fails", func(f *withdrawAccountFixture) {
			f.expectLocked()
			f.users.EXPECT().Delete(inTxMatcher{}, f.user.ID()).Return(errDBFailure)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newWithdrawAccountFixture(t)
			tt.expect(f)

			err := f.execute()
			if !errors.Is(err, errDBFailure) {
				t.Fatalf("expected errDBFailure, got %v", err)
			}
			if !errors.Is(f.tx.result, errDBFailure) {
				t.Errorf("transaction result = %v, want errDBFailure (rolled back)", f.tx.result)
			}
		})
	}
}

// A password change or setup on another device that committed first deleted
// this session under the same lock, so a possibly leaked session cannot
// withdraw the account within its reauthentication window (SPEC-014). The
// strict mock fails on Delete.
func TestWithdrawAccountCommand_Execute_SessionDeletedBeforeLock_ReturnsSessionNotFound(t *testing.T) {
	f := newWithdrawAccountFixture(t)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(false, nil)

	err := f.execute()
	if !errors.Is(err, session.ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}
	if !errors.Is(f.tx.result, session.ErrSessionNotFound) {
		t.Errorf("transaction result = %v, want ErrSessionNotFound (rolled back)", f.tx.result)
	}
}
