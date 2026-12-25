package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	changemock "github.com/Haya372/ai-trial/backend/domain/emailchangerequest/generated"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	challengemock "github.com/Haya372/ai-trial/backend/domain/twofactorchallenge/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

type setupPasswordFixture struct {
	*loginFixture

	changes    *changemock.MockRepository
	challenges *challengemock.MockRepository
	cmd        *authuc.SetupPasswordCommand
	user       user.User
	sess       session.Session
}

// newSetupPasswordFixture signs in a passwordless user whose session was
// reauthenticated reauthAgo before fixedNow. Its strict mocks fail on any
// repository call the test does not expect.
func newSetupPasswordFixture(t *testing.T, reauthAgo time.Duration) *setupPasswordFixture {
	t.Helper()
	f := newLoginFixture(t)
	ctrl := gomock.NewController(t)
	changes := changemock.NewMockRepository(ctrl)
	challenges := challengemock.NewMockRepository(ctrl)
	u := user.NewWithoutPassword(uuid.New(), f.email, "U")
	sess := sessiontest.New(t, uuid.New(), u.ID(), session.ExpiresAt(fixedNow)).
		MarkReauthenticated(fixedNow.Add(-reauthAgo))
	return &setupPasswordFixture{
		loginFixture: f,
		changes:      changes,
		challenges:   challenges,
		cmd: authuc.NewSetupPasswordCommand(
			f.users, f.sessions, changes, challenges, f.tx, testutil.FixedClock{Time: fixedNow},
		),
		user: u,
		sess: sess,
	}
}

// expectLocked also expects the session check that follows a successful row
// lock, finding the session still stored.
func (f *setupPasswordFixture) expectLocked(u user.User, err error) {
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(u, err)
	if err == nil {
		f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(true, nil)
	}
}

func (f *setupPasswordFixture) execute(password string) error {
	return f.cmd.Execute(context.Background(), authuc.SetupPasswordInput{
		User: f.user, Session: f.sess, NewPassword: password,
	})
}

func TestSetupPasswordCommand_Execute_Reauthenticated_SetsPasswordAndSignsOutOthers(t *testing.T) {
	f := newSetupPasswordFixture(t, time.Minute)
	f.expectLocked(f.user, nil)
	updated := f.captureUpdate()
	f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, f.user.ID(), f.sess.ID()).Return(nil)
	f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)
	f.challenges.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)

	if err := f.execute(newPassword); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := (*updated).ComparePasswordOnce(newPassword); err != nil {
		t.Errorf("new password does not match the saved hash: %v", err)
	}
	if f.tx.calls != 1 || f.tx.result != nil {
		t.Errorf("RunInTx calls = %d, result = %v, want one committed transaction", f.tx.calls, f.tx.result)
	}
}

// The session is not updated: the strict session mock fails on Update.
func TestSetupPasswordCommand_Execute_Reauthenticated_KeepsReauthTimeAndFailures(t *testing.T) {
	f := newSetupPasswordFixture(t, time.Minute)
	f.expectLocked(f.user, nil)
	updated := f.captureUpdate()
	f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, gomock.Any(), gomock.Any()).Return(nil)
	f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
	f.challenges.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)

	if err := f.execute(newPassword); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := (*updated).FailedLoginCount(); got != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", got)
	}
	if got := (*updated).LockedUntil(); got != nil {
		t.Errorf("LockedUntil() = %v, want nil", got)
	}
}

// The reauthentication is judged before the password, so an expired session
// with a malformed password is told to reauthenticate (SPEC-014).
func TestSetupPasswordCommand_Execute_NotReauthenticated_ReturnsReauthRequired(t *testing.T) {
	tests := []struct {
		name     string
		sess     func(f *setupPasswordFixture) session.Session
		password string
	}{
		{caseNeverReauthenticated, func(f *setupPasswordFixture) session.Session {
			return sessiontest.New(t, f.sess.ID(), f.user.ID(), session.ExpiresAt(fixedNow))
		}, newPassword},
		{caseExpiredExactlyNow, func(f *setupPasswordFixture) session.Session {
			return f.sess.MarkReauthenticated(fixedNow.Add(-session.ReauthenticationWindow))
		}, newPassword},
		{"expired with malformed password", func(f *setupPasswordFixture) session.Session {
			return f.sess.MarkReauthenticated(fixedNow.Add(-session.ReauthenticationWindow))
		}, malformedPassword},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newSetupPasswordFixture(t, 0)
			f.sess = tt.sess(f)

			if err := f.execute(tt.password); !errors.Is(err, authuc.ErrReauthRequired) {
				t.Errorf("error = %v, want ErrReauthRequired", err)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
			}
		})
	}
}

func TestSetupPasswordCommand_Execute_ReauthenticatedJustInTime_IsAccepted(t *testing.T) {
	f := newSetupPasswordFixture(t, session.ReauthenticationWindow-time.Nanosecond)
	f.expectLocked(f.user, nil)
	f.captureUpdate()
	f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, gomock.Any(), gomock.Any()).Return(nil)
	f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
	f.challenges.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)

	if err := f.execute(newPassword); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSetupPasswordCommand_Execute_InvalidPassword_ReturnsValidationError(t *testing.T) {
	f := newSetupPasswordFixture(t, time.Minute)

	var ve *domain.ValidationError
	if err := f.execute(malformedPassword); !errors.As(err, &ve) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	if len(ve.Details) != 1 || ve.Details[0].Field != "newPassword" || ve.Details[0].Code != user.CodePasswordTooShort {
		t.Errorf("Details = %+v, want one TOO_SHORT on newPassword", ve.Details)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
	}
}

// The check runs on the locked row, so a password set from another tab after
// RequireAuth read the user is detected and rolls back.
func TestSetupPasswordCommand_Execute_PasswordAlreadySet_RollsBack(t *testing.T) {
	f := newSetupPasswordFixture(t, time.Minute)
	f.expectLocked(f.loginFixture.user(t, f.user.ID(), userState{}), nil)

	if err := f.execute(newPassword); !errors.Is(err, user.ErrPasswordAlreadySet) {
		t.Errorf("error = %v, want ErrPasswordAlreadySet", err)
	}
	if f.tx.result == nil {
		t.Error("transaction returned nil, want an error so it rolls back")
	}
}

// A password already visible when RequireAuth read the user is rejected
// without spending bcrypt or a transaction (SPEC-014).
func TestSetupPasswordCommand_Execute_PasswordAlreadySetBeforeRequest_ReturnsWithoutTransaction(t *testing.T) {
	f := newSetupPasswordFixture(t, time.Minute)
	f.user = f.loginFixture.user(t, f.user.ID(), userState{})

	if err := f.execute(newPassword); !errors.Is(err, user.ErrPasswordAlreadySet) {
		t.Errorf("error = %v, want ErrPasswordAlreadySet", err)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
	}
}

// A concurrent setup or change from another device that committed first
// deleted this session, so the request is answered as signed out rather than
// as a password already set (SPEC-014).
func TestSetupPasswordCommand_Execute_SessionDeletedWhileWaitingForLock_RollsBack(t *testing.T) {
	f := newSetupPasswordFixture(t, time.Minute)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).
		Return(f.loginFixture.user(t, f.user.ID(), userState{}), nil)
	f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(false, nil)

	if err := f.execute(newPassword); !errors.Is(err, session.ErrSessionNotFound) {
		t.Errorf("error = %v, want ErrSessionNotFound", err)
	}
	if f.tx.result == nil {
		t.Error("transaction returned nil, want an error so it rolls back")
	}
}

// Every error below must also roll the transaction back.
func TestSetupPasswordCommand_Execute_RepositoryErrors(t *testing.T) {
	tests := []struct {
		name   string
		expect func(f *setupPasswordFixture)
		want   error
	}{
		{caseUserDeletedBeforeLock, func(f *setupPasswordFixture) {
			f.expectLocked(nil, user.ErrUserNotFound)
		}, user.ErrUserNotFound},
		{caseRowLockFails, func(f *setupPasswordFixture) {
			f.expectLocked(nil, errDBFailure)
		}, errDBFailure},
		{caseCheckingSessionFails, func(f *setupPasswordFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
			f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(false, errDBFailure)
		}, errDBFailure},
		{"updating the user fails", func(f *setupPasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{"deleting other sessions fails", func(f *setupPasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, gomock.Any(), gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{"deleting the email change link fails", func(f *setupPasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, gomock.Any(), gomock.Any()).Return(nil)
			f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{"deleting the two-factor challenges fails", func(f *setupPasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, gomock.Any(), gomock.Any()).Return(nil)
			f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
			f.challenges.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newSetupPasswordFixture(t, time.Minute)
			tt.expect(f)

			if err := f.execute(newPassword); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if f.tx.result == nil {
				t.Error("transaction returned nil, want an error so it rolls back")
			}
		})
	}
}
