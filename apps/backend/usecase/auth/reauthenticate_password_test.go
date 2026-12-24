package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

type reauthFixture struct {
	*loginFixture

	reauth *authuc.ReauthenticatePasswordCommand
	user   user.User
	sess   session.Session
}

// newReauthFixture signs in a user in state s. Its strict mocks fail on any
// repository call the test does not expect.
func newReauthFixture(t *testing.T, s userState) *reauthFixture {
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
	u := f.user(t, uuid.New(), s)
	return &reauthFixture{
		loginFixture: f,
		reauth: authuc.NewReauthenticatePasswordCommand(
			f.users, f.sessions, f.notifs, f.tx, testutil.FixedClock{Time: fixedNow}, registry, origin,
		),
		user: u,
		sess: sessiontest.New(t, uuid.New(), u.ID(), session.ExpiresAt(fixedNow)),
	}
}

func (f *reauthFixture) expectLocked(u user.User, err error) {
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(u, err)
}

func (f *reauthFixture) captureSessionUpdate() *session.Session {
	var got session.Session
	f.sessions.EXPECT().Update(inTxMatcher{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, s session.Session) error {
			got = s
			return nil
		})
	return &got
}

func (f *reauthFixture) execute(password string) error {
	return f.reauth.Execute(context.Background(), authuc.ReauthenticatePasswordInput{
		User: f.user, Session: f.sess, Password: password,
	})
}

func TestReauthenticatePasswordCommand_Execute_CorrectPassword_MarksCurrentSession(t *testing.T) {
	f := newReauthFixture(t, userState{})
	f.expectLocked(f.user, nil)
	updated := f.captureSessionUpdate()

	if err := f.execute(testPassword); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if (*updated).ID() != f.sess.ID() {
		t.Errorf("updated session = %v, want %v", (*updated).ID(), f.sess.ID())
	}
	if got := (*updated).ReauthenticatedAt(); got == nil || !got.Equal(fixedNow) {
		t.Errorf("ReauthenticatedAt() = %v, want %v", got, fixedNow)
	}
}

func TestReauthenticatePasswordCommand_Execute_CorrectPassword_ClearsLoginFailures(t *testing.T) {
	tests := []struct {
		name  string
		state userState
	}{
		{caseFailuresCounted, userState{failedCount: 4}},
		{"lock expired", userState{lockedUntil: new(fixedNow.Add(-time.Minute))}},
		{"lock expires exactly now", userState{lockedUntil: new(fixedNow)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newReauthFixture(t, tt.state)
			f.expectLocked(f.user, nil)
			updated := f.captureUpdate()
			f.captureSessionUpdate()

			if err := f.execute(testPassword); err != nil {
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

func TestReauthenticatePasswordCommand_Execute_WrongPassword_CountsFailureAndCommits(t *testing.T) {
	for _, password := range []string{wrongPassword, malformedPassword} {
		t.Run(password, func(t *testing.T) {
			f := newReauthFixture(t, userState{failedCount: 1})
			f.expectLocked(f.user, nil)
			updated := f.captureUpdate()

			if err := f.execute(password); !errors.Is(err, user.ErrPasswordMismatch) {
				t.Fatalf("error = %v, want ErrPasswordMismatch", err)
			}
			if got := (*updated).FailedLoginCount(); got != 2 {
				t.Errorf("FailedLoginCount() = %d, want 2", got)
			}
			if f.tx.result != nil {
				t.Errorf("transaction returned %v, want nil so the failure count commits", f.tx.result)
			}
		})
	}
}

// The count comes from the locked row, not from the row RequireAuth read.
func TestReauthenticatePasswordCommand_Execute_FifthWrongPassword_LocksAndRequestsEmail(t *testing.T) {
	f := newReauthFixture(t, userState{failedCount: 3})
	f.expectLocked(f.loginFixture.user(t, f.user.ID(), userState{failedCount: user.MaxFailedLoginAttempts - 1}), nil)
	updated := f.captureUpdate()
	notification := f.captureNotification()

	if err := f.execute(wrongPassword); !errors.Is(err, user.ErrPasswordMismatch) {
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

func TestReauthenticatePasswordCommand_Execute_Locked_RejectsWithoutChanges(t *testing.T) {
	for _, password := range []string{testPassword, wrongPassword} {
		t.Run(password, func(t *testing.T) {
			f := newReauthFixture(t, userState{failedCount: 2, lockedUntil: new(fixedNow.Add(time.Second))})
			f.expectLocked(f.user, nil)

			if err := f.execute(password); !errors.Is(err, authuc.ErrAccountLocked) {
				t.Errorf("error = %v, want ErrAccountLocked", err)
			}
			if f.tx.result != nil {
				t.Errorf("transaction returned %v, want nil", f.tx.result)
			}
		})
	}
}

func TestReauthenticatePasswordCommand_Execute_PasswordChangedDuringComparison_RejectsWithoutChanges(t *testing.T) {
	// One password matches only the old hash and the other only the new one.
	for _, password := range []string{testPassword, wrongPassword} {
		t.Run(password, func(t *testing.T) {
			f := newReauthFixture(t, userState{})
			f.expectLocked(f.loginFixture.user(t, f.user.ID(), userState{password: wrongPassword}), nil)

			if err := f.execute(password); !errors.Is(err, user.ErrPasswordMismatch) {
				t.Errorf("error = %v, want ErrPasswordMismatch", err)
			}
		})
	}
}

func TestReauthenticatePasswordCommand_Execute_NoPassword_ReturnsPasswordNotSetWithoutLocking(t *testing.T) {
	for _, password := range []string{testPassword, malformedPassword} {
		t.Run(password, func(t *testing.T) {
			f := newReauthFixture(t, userState{})
			f.user = user.NewWithoutPassword(f.user.ID(), f.email, "U")

			if err := f.execute(password); !errors.Is(err, user.ErrPasswordNotSet) {
				t.Errorf("error = %v, want ErrPasswordNotSet", err)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
			}
		})
	}
}

func TestReauthenticatePasswordCommand_Execute_EmptyPassword_ReturnsValidationErrorWithoutDetails(t *testing.T) {
	f := newReauthFixture(t, userState{})

	var ve *domain.ValidationError
	if err := f.execute(""); !errors.As(err, &ve) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	if len(ve.Details) != 0 {
		t.Errorf("Details = %v, want none", ve.Details)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
	}
}

// Every error below must also roll the transaction back.
func TestReauthenticatePasswordCommand_Execute_RepositoryErrors(t *testing.T) {
	tests := []struct {
		name     string
		password string
		state    userState
		expect   func(f *reauthFixture)
		want     error
	}{
		{caseUserDeletedBeforeLock, testPassword, userState{}, func(f *reauthFixture) {
			f.expectLocked(nil, user.ErrUserNotFound)
		}, user.ErrUserNotFound},
		{caseRowLockFails, testPassword, userState{}, func(f *reauthFixture) {
			f.expectLocked(nil, errDBFailure)
		}, errDBFailure},
		{"clearing failures fails", testPassword, userState{failedCount: 1}, func(f *reauthFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{"session deleted", testPassword, userState{}, func(f *reauthFixture) {
			f.expectLocked(f.user, nil)
			f.sessions.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(session.ErrSessionNotFound)
		}, session.ErrSessionNotFound},
		{"counting the failure fails", wrongPassword, userState{}, func(f *reauthFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{caseRequestingEmailFails, wrongPassword, userState{failedCount: 4}, func(f *reauthFixture) {
			f.expectLocked(f.user, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newReauthFixture(t, tt.state)
			tt.expect(f)

			if err := f.execute(tt.password); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if f.tx.result == nil {
				t.Error("transaction returned nil, want an error so it rolls back")
			}
		})
	}
}
