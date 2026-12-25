package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	changemock "github.com/Haya372/ai-trial/backend/domain/emailchangerequest/generated"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	challengemock "github.com/Haya372/ai-trial/backend/domain/twofactorchallenge/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

type changePasswordFixture struct {
	*loginFixture

	changes    *changemock.MockRepository
	challenges *challengemock.MockRepository
	cmd        *authuc.ChangePasswordCommand
	user       user.User
	sess       session.Session
}

// newChangePasswordFixture signs in a user in state s. Its strict mocks fail
// on any repository call the test does not expect.
func newChangePasswordFixture(t *testing.T, s userState) *changePasswordFixture {
	t.Helper()
	f := newLoginFixture(t)
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry() unexpected error: %v", err)
	}
	origin, err := authuc.NewWebAppOrigin(loginTestOrigin)
	if err != nil {
		t.Fatalf("NewWebAppOrigin() unexpected error: %v", err)
	}
	ctrl := gomock.NewController(t)
	changes := changemock.NewMockRepository(ctrl)
	challenges := challengemock.NewMockRepository(ctrl)
	u := f.user(t, uuid.New(), s)
	return &changePasswordFixture{
		loginFixture: f,
		changes:      changes,
		challenges:   challenges,
		cmd: authuc.NewChangePasswordCommand(
			f.users, f.sessions, changes, challenges, f.notifs, f.tx, testutil.FixedClock{Time: fixedNow}, registry, origin,
		),
		user: u,
		sess: sessiontest.New(t, uuid.New(), u.ID(), session.ExpiresAt(fixedNow)),
	}
}

// expectLocked also expects the session check that follows a successful row
// lock, finding the session still stored.
func (f *changePasswordFixture) expectLocked(u user.User, err error) {
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(u, err)
	if err == nil {
		f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(true, nil)
	}
}

// expectSuccessWrites expects every write of a successful change and returns
// the saved user and session.
func (f *changePasswordFixture) expectSuccessWrites() (*user.User, *session.Session) {
	updated := f.captureUpdate()
	var sess session.Session
	f.sessions.EXPECT().Update(inTxMatcher{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, s session.Session) error {
			sess = s
			return nil
		})
	f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, f.user.ID(), f.sess.ID()).Return(nil)
	f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)
	f.challenges.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)
	return updated, &sess
}

func (f *changePasswordFixture) execute(current, next string) error {
	return f.cmd.Execute(context.Background(), authuc.ChangePasswordInput{
		User: f.user, Session: f.sess, CurrentPassword: current, NewPassword: next,
	})
}

func TestChangePasswordCommand_Execute_CorrectPassword_ChangesPasswordAndSignsOutOthers(t *testing.T) {
	f := newChangePasswordFixture(t, userState{})
	f.expectLocked(f.user, nil)
	updated, sess := f.expectSuccessWrites()

	if err := f.execute(testPassword, newPassword); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := (*updated).ComparePasswordOnce(newPassword); err != nil {
		t.Errorf("new password does not match the saved hash: %v", err)
	}
	if (*sess).ID() != f.sess.ID() {
		t.Errorf("updated session = %v, want %v", (*sess).ID(), f.sess.ID())
	}
	if got := (*sess).ReauthenticatedAt(); got == nil || !got.Equal(fixedNow) {
		t.Errorf("ReauthenticatedAt() = %v, want %v", got, fixedNow)
	}
	if f.tx.calls != 1 || f.tx.result != nil {
		t.Errorf("RunInTx calls = %d, result = %v, want one committed transaction", f.tx.calls, f.tx.result)
	}
}

func TestChangePasswordCommand_Execute_CorrectPassword_ClearsLoginFailures(t *testing.T) {
	tests := []struct {
		name  string
		state userState
	}{
		{caseFailuresCounted, userState{failedCount: 4}},
		{"lock expired", userState{lockedUntil: new(fixedNow.Add(-time.Minute))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newChangePasswordFixture(t, tt.state)
			f.expectLocked(f.user, nil)
			updated, _ := f.expectSuccessWrites()

			if err := f.execute(testPassword, newPassword); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := (*updated).FailedLoginCount(); got != 0 {
				t.Errorf("FailedLoginCount() = %d, want 0", got)
			}
			if got := (*updated).LockedUntil(); got != nil {
				t.Errorf("LockedUntil() = %v, want nil", got)
			}
		})
	}
}

// The new password is checked first, so a wrong current password is neither
// compared nor counted (SPEC-014).
func TestChangePasswordCommand_Execute_InvalidNewPassword_ReturnsValidationErrorWithoutComparing(t *testing.T) {
	tests := []struct {
		name     string
		password string
		wantCode string
	}{
		{"too short", "Short1!", user.CodePasswordTooShort},
		{"too long", "Aa1!" + strings.Repeat("a", 69), user.CodePasswordTooLong},
		{"not ascii", "Pässword1!", user.CodePasswordNotASCII},
		{"no symbol", "Password12", user.CodePasswordInsufficientComplexity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newChangePasswordFixture(t, userState{})

			var ve *domain.ValidationError
			if err := f.execute(wrongPassword, tt.password); !errors.As(err, &ve) {
				t.Fatalf("error = %v, want ValidationError", err)
			}
			if len(ve.Details) != 1 || ve.Details[0].Field != "newPassword" || ve.Details[0].Code != tt.wantCode {
				t.Errorf("Details = %+v, want one %s on newPassword", ve.Details, tt.wantCode)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
			}
		})
	}
}

func TestChangePasswordCommand_Execute_EmptyCurrentPassword_ReturnsValidationErrorWithoutDetails(t *testing.T) {
	f := newChangePasswordFixture(t, userState{})

	var ve *domain.ValidationError
	if err := f.execute("", newPassword); !errors.As(err, &ve) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	if len(ve.Details) != 0 {
		t.Errorf("Details = %v, want none", ve.Details)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
	}
}

func TestChangePasswordCommand_Execute_WrongPassword_CountsFailureAndCommits(t *testing.T) {
	for _, password := range []string{wrongPassword, malformedPassword} {
		t.Run(password, func(t *testing.T) {
			f := newChangePasswordFixture(t, userState{failedCount: 1})
			f.expectLocked(f.user, nil)
			updated := f.captureUpdate()

			if err := f.execute(password, newPassword); !errors.Is(err, user.ErrPasswordMismatch) {
				t.Fatalf("error = %v, want ErrPasswordMismatch", err)
			}
			if got := (*updated).FailedLoginCount(); got != 2 {
				t.Errorf("FailedLoginCount() = %d, want 2", got)
			}
			if (*updated).PasswordHash() != f.user.PasswordHash() {
				t.Error("password hash changed, want it kept")
			}
			if f.tx.result != nil {
				t.Errorf("transaction returned %v, want nil so the failure count commits", f.tx.result)
			}
		})
	}
}

// The count comes from the locked row, not from the row RequireAuth read.
func TestChangePasswordCommand_Execute_FifthWrongPassword_LocksAndRequestsEmail(t *testing.T) {
	f := newChangePasswordFixture(t, userState{failedCount: 3})
	f.expectLocked(f.loginFixture.user(t, f.user.ID(), userState{failedCount: user.MaxFailedLoginAttempts - 1}), nil)
	updated := f.captureUpdate()
	notification := f.captureNotification()

	if err := f.execute(wrongPassword, newPassword); !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("error = %v, want ErrPasswordMismatch", err)
	}
	if f.tx.result != nil {
		t.Errorf("transaction returned %v, want nil so the lock commits", f.tx.result)
	}
	wantLockedUntil := fixedNow.Add(user.LockDuration)
	if got := (*updated).LockedUntil(); got == nil || !got.Equal(wantLockedUntil) {
		t.Errorf("LockedUntil() = %v, want %v", got, wantLockedUntil)
	}
	n := *notification
	if n.Kind() != emailnotification.EmailKindAccountLocked {
		t.Errorf("Kind() = %q, want %q", n.Kind(), emailnotification.EmailKindAccountLocked)
	}
	if n.UserID() != f.user.ID() {
		t.Errorf("UserID() = %v, want %v", n.UserID(), f.user.ID())
	}
	if got := n.TemplateParams().Values()["resetRequestUrl"]; got != wantResetRequestURL {
		t.Errorf("resetRequestUrl = %q, want %q", got, wantResetRequestURL)
	}
}

func TestChangePasswordCommand_Execute_Locked_RejectsWithoutChanges(t *testing.T) {
	for _, password := range []string{testPassword, wrongPassword} {
		t.Run(password, func(t *testing.T) {
			f := newChangePasswordFixture(t, userState{failedCount: 2, lockedUntil: new(fixedNow.Add(time.Second))})
			f.expectLocked(f.user, nil)

			if err := f.execute(password, newPassword); !errors.Is(err, authuc.ErrAccountLocked) {
				t.Errorf("error = %v, want ErrAccountLocked", err)
			}
			if f.tx.result != nil {
				t.Errorf("transaction returned %v, want nil", f.tx.result)
			}
		})
	}
}

func TestChangePasswordCommand_Execute_PasswordChangedDuringComparison_RejectsWithoutChanges(t *testing.T) {
	// One password matches only the old hash and the other only the new one.
	for _, password := range []string{testPassword, wrongPassword} {
		t.Run(password, func(t *testing.T) {
			f := newChangePasswordFixture(t, userState{})
			f.expectLocked(f.loginFixture.user(t, f.user.ID(), userState{password: wrongPassword}), nil)

			if err := f.execute(password, newPassword); !errors.Is(err, user.ErrPasswordMismatch) {
				t.Errorf("error = %v, want ErrPasswordMismatch", err)
			}
		})
	}
}

// The passwordless case is judged on the locked row, after the comparison,
// and rolls back (SPEC-014).
func TestChangePasswordCommand_Execute_NoPassword_ReturnsPasswordNotSetAndRollsBack(t *testing.T) {
	for _, password := range []string{testPassword, malformedPassword} {
		t.Run(password, func(t *testing.T) {
			f := newChangePasswordFixture(t, userState{})
			f.user = user.NewWithoutPassword(f.user.ID(), f.email, "U")
			f.expectLocked(f.user, nil)

			if err := f.execute(password, newPassword); !errors.Is(err, user.ErrPasswordNotSet) {
				t.Errorf("error = %v, want ErrPasswordNotSet", err)
			}
			if f.tx.result == nil {
				t.Error("transaction returned nil, want an error so it rolls back")
			}
		})
	}
}

// A concurrent change or setup from another device that committed first
// deleted this session, so the request is answered as signed out, before the
// password checks that would otherwise reject it (SPEC-014).
func TestChangePasswordCommand_Execute_SessionDeletedWhileWaitingForLock_RollsBack(t *testing.T) {
	tests := []struct {
		name     string
		password string
		locked   userState
	}{
		{"password changed by the other device", testPassword, userState{password: wrongPassword}},
		{"wrong password", wrongPassword, userState{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newChangePasswordFixture(t, userState{})
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).
				Return(f.loginFixture.user(t, f.user.ID(), tt.locked), nil)
			f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(false, nil)

			if err := f.execute(tt.password, newPassword); !errors.Is(err, session.ErrSessionNotFound) {
				t.Errorf("error = %v, want ErrSessionNotFound", err)
			}
			if f.tx.result == nil {
				t.Error("transaction returned nil, want an error so it rolls back")
			}
		})
	}
}

// Every error below must also roll the transaction back.
func TestChangePasswordCommand_Execute_RepositoryErrors(t *testing.T) {
	tests := []struct {
		name     string
		password string
		state    userState
		expect   func(f *changePasswordFixture)
		want     error
	}{
		{caseUserDeletedBeforeLock, testPassword, userState{}, func(f *changePasswordFixture) {
			f.expectLocked(nil, user.ErrUserNotFound)
		}, user.ErrUserNotFound},
		{caseRowLockFails, testPassword, userState{}, func(f *changePasswordFixture) {
			f.expectLocked(nil, errDBFailure)
		}, errDBFailure},
		{caseCheckingSessionFails, testPassword, userState{}, func(f *changePasswordFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
			f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(false, errDBFailure)
		}, errDBFailure},
		{"updating the user fails", testPassword, userState{}, func(f *changePasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{"session deleted", testPassword, userState{}, func(f *changePasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(session.ErrSessionNotFound)
		}, session.ErrSessionNotFound},
		{"deleting other sessions fails", testPassword, userState{}, func(f *changePasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, gomock.Any(), gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{"deleting the email change link fails", testPassword, userState{}, func(f *changePasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, gomock.Any(), gomock.Any()).Return(nil)
			f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{"deleting the two-factor challenges fails", testPassword, userState{}, func(f *changePasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().DeleteOthersByUserID(inTxMatcher{}, gomock.Any(), gomock.Any()).Return(nil)
			f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
			f.challenges.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{caseCountingFailureFails, wrongPassword, userState{}, func(f *changePasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{caseRequestingEmailFails, wrongPassword, userState{failedCount: 4}, func(f *changePasswordFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newChangePasswordFixture(t, tt.state)
			tt.expect(f)

			if err := f.execute(tt.password, newPassword); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if f.tx.result == nil {
				t.Error("transaction returned nil, want an error so it rolls back")
			}
		})
	}
}
