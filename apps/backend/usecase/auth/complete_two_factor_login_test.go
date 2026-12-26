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
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

// twoFactorLoginFixture reuses the disablement fixture for a user with
// two-factor authentication enabled, its codes and the strict mocks.
type twoFactorLoginFixture struct {
	*disableTwoFactorFixture

	cmd       *authuc.CompleteTwoFactorLoginCommand
	challenge twofactorchallenge.TwoFactorChallenge
	token     twofactorchallenge.Token
}

func newTwoFactorLoginFixture(t *testing.T, s userState) *twoFactorLoginFixture {
	t.Helper()
	d := newDisableTwoFactorFixture(t, s)
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry() unexpected error: %v", err)
	}
	origin, err := authuc.NewWebAppOrigin(loginTestOrigin)
	if err != nil {
		t.Fatalf("NewWebAppOrigin() unexpected error: %v", err)
	}
	f := &twoFactorLoginFixture{disableTwoFactorFixture: d}
	f.cmd = authuc.NewCompleteTwoFactorLoginCommand(authuc.CompleteTwoFactorLoginDeps{
		Users: d.users, Sessions: d.sessions, Notifications: d.notifs,
		Credentials: d.creds, Challenges: d.challenges,
		Tx: d.tx, Clock: testutil.FixedClock{Time: fixedNow}, Templates: registry, Origin: origin,
		Cipher: twofactortest.Cipher{Current: 1}, Hasher: twofactortest.Hasher{Current: 1},
	})
	f.issueChallenge(t, fixedNow.Add(-time.Minute))
	return f
}

func (f *twoFactorLoginFixture) issueChallenge(t *testing.T, at time.Time) {
	t.Helper()
	c, token, err := twofactorchallenge.Issue(f.user.ID(), at)
	if err != nil {
		t.Fatalf("Issue() unexpected error: %v", err)
	}
	f.challenge, f.token = c, token
}

// expectFound expects the lookup before the transaction to find the challenge.
func (f *twoFactorLoginFixture) expectFound() {
	f.challenges.EXPECT().FindByTokenHash(gomock.Any(), f.token.Hash()).Return(f.challenge, nil)
}

// expectLocked expects the found challenge and the row locks in the order
// users, challenge, credential, each returning the fixture's value.
func (f *twoFactorLoginFixture) expectLocked(u user.User) {
	f.expectFound()
	gomock.InOrder(
		f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(u, nil),
		f.challenges.EXPECT().FindByTokenHashForUpdate(inTxMatcher{}, f.token.Hash()).Return(f.challenge, nil),
		f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.cred, nil),
	)
}

// expectLoggedIn expects the writes every successful login makes, and
// returns the hash the session was stored with.
func (f *twoFactorLoginFixture) expectLoggedIn() *session.TokenHash {
	f.challenges.EXPECT().Delete(inTxMatcher{}, f.token.Hash()).Return(nil)
	return f.captureSessionCreate(f.user.ID())
}

func (f *twoFactorLoginFixture) withCode(code string) (authuc.CompleteTwoFactorLoginOutput, error) {
	return f.cmd.Execute(context.Background(), authuc.CompleteTwoFactorLoginInput{Token: f.token, Code: &code})
}

func (f *twoFactorLoginFixture) withRecoveryCode(code string) (authuc.CompleteTwoFactorLoginOutput, error) {
	return f.cmd.Execute(context.Background(), authuc.CompleteTwoFactorLoginInput{Token: f.token, RecoveryCode: &code})
}

func (f *twoFactorLoginFixture) currentStep() int64 {
	return fixedNow.Unix() / totp.PeriodSeconds
}

func TestCompleteTwoFactorLoginCommand_Execute_InvalidInput_ReturnsValidationError(t *testing.T) {
	tests := []struct {
		name         string
		code         *string
		recoveryCode *string
	}{
		{"neither given", nil, nil},
		{"both blank", new(" "), new("")},
		{"both given", new("123456"), new("abcde-fghjk")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTwoFactorLoginFixture(t, userState{})

			out, err := f.cmd.Execute(context.Background(), authuc.CompleteTwoFactorLoginInput{
				Token: f.token, Code: tt.code, RecoveryCode: tt.recoveryCode,
			})

			if _, ok := errors.AsType[*domain.ValidationError](err); !ok {
				t.Fatalf("error = %v, want ValidationError", err)
			}
			if out.SecondFactor != authuc.SecondFactorUnknown {
				t.Errorf("SecondFactor = %q, want %q", out.SecondFactor, authuc.SecondFactorUnknown)
			}
		})
	}
}

func TestCompleteTwoFactorLoginCommand_Execute_ChallengeGoneBeforeTx_ReturnsGone(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(*testing.T, *twoFactorLoginFixture)
		want    error
	}{
		{
			"no challenge for the token",
			func(_ *testing.T, f *twoFactorLoginFixture) {
				f.challenges.EXPECT().FindByTokenHash(gomock.Any(), f.token.Hash()).
					Return(nil, twofactorchallenge.ErrTwoFactorChallengeNotFound)
			},
			twofactorchallenge.ErrTwoFactorChallengeNotFound,
		},
		{
			caseExpiredExactlyNow,
			func(t *testing.T, f *twoFactorLoginFixture) {
				t.Helper()
				f.issueChallenge(t, fixedNow.Add(-twofactorchallenge.ExpiryDuration))
				f.expectFound()
			},
			twofactorchallenge.ErrTwoFactorChallengeExpired,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTwoFactorLoginFixture(t, userState{})
			tt.prepare(t, f)

			_, err := f.withCode(f.code(t))

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if f.tx.calls != 0 {
				t.Errorf("transaction ran %d times, want none", f.tx.calls)
			}
		})
	}
}

func TestCompleteTwoFactorLoginCommand_Execute_ChallengeGoneUnderLock_RollsBackAsGone(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(*testing.T, *twoFactorLoginFixture)
		want    error
	}{
		{
			"user deleted",
			func(_ *testing.T, f *twoFactorLoginFixture) {
				f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, user.ErrUserNotFound)
			},
			twofactorchallenge.ErrTwoFactorChallengeNotFound,
		},
		{
			"challenge deleted by a concurrent login",
			func(_ *testing.T, f *twoFactorLoginFixture) {
				f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
				f.challenges.EXPECT().FindByTokenHashForUpdate(inTxMatcher{}, f.token.Hash()).
					Return(nil, twofactorchallenge.ErrTwoFactorChallengeNotFound)
			},
			twofactorchallenge.ErrTwoFactorChallengeNotFound,
		},
		{
			"challenge expired while waiting for the lock",
			func(t *testing.T, f *twoFactorLoginFixture) {
				t.Helper()
				expired, err := twofactorchallenge.Restore(twofactorchallenge.RestoreParams{
					TokenHash: f.token.Hash(), UserID: f.user.ID(),
					ExpiresAt: fixedNow, CreatedAt: fixedNow.Add(-twofactorchallenge.ExpiryDuration),
				})
				if err != nil {
					t.Fatalf("Restore() unexpected error: %v", err)
				}
				f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
				f.challenges.EXPECT().FindByTokenHashForUpdate(inTxMatcher{}, f.token.Hash()).Return(expired, nil)
			},
			twofactorchallenge.ErrTwoFactorChallengeExpired,
		},
		{
			"two-factor authentication disabled",
			func(_ *testing.T, f *twoFactorLoginFixture) {
				f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
				f.challenges.EXPECT().FindByTokenHashForUpdate(inTxMatcher{}, f.token.Hash()).Return(f.challenge, nil)
				f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).
					Return(nil, twofactorcredential.ErrTwoFactorNotEnabled)
			},
			twofactorchallenge.ErrTwoFactorChallengeNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTwoFactorLoginFixture(t, userState{})
			f.expectFound()
			tt.prepare(t, f)

			_, err := f.withCode(f.code(t))

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if f.tx.result == nil {
				t.Error("transaction committed, want rollback")
			}
		})
	}
}

func TestCompleteTwoFactorLoginCommand_Execute_CorrectAuthenticatorCode_IssuesSession(t *testing.T) {
	f := newTwoFactorLoginFixture(t, userState{failedCount: 4})
	f.expectLocked(f.user)
	var verified twofactorcredential.TwoFactorCredential
	f.creds.EXPECT().UpdateVerification(inTxMatcher{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, c twofactorcredential.TwoFactorCredential) error {
			verified = c
			return nil
		})
	saved := f.captureUpdate()
	storedHash := f.expectLoggedIn()

	out, err := f.withCode(" " + f.code(t) + " ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if out.SecondFactor != authuc.SecondFactorAuthenticator {
		t.Errorf("SecondFactor = %q, want %q", out.SecondFactor, authuc.SecondFactorAuthenticator)
	}
	if out.User.ID() != f.user.ID() {
		t.Errorf("User.ID() = %v, want %v", out.User.ID(), f.user.ID())
	}
	if out.SessionToken.String() == "" || *storedHash != out.SessionToken.Hash() {
		t.Errorf("stored session hash %q, want the hash of the returned token", storedHash.String())
	}
	if out.RecoveryCodeRemaining != nil {
		t.Errorf("RecoveryCodeRemaining = %d, want nil", *out.RecoveryCodeRemaining)
	}
	if got := verified.LastUsedTimeStep(); got != f.currentStep() {
		t.Errorf("saved LastUsedTimeStep = %d, want %d", got, f.currentStep())
	}
	assertCleared(t, *saved)
	if f.tx.result != nil {
		t.Errorf("transaction result = %v, want commit", f.tx.result)
	}
}

// A clean account has nothing to clear, so the strict mock fails on an
// unexpected users UPDATE.
func TestCompleteTwoFactorLoginCommand_Execute_CleanAccount_SkipsClearingFailures(t *testing.T) {
	f := newTwoFactorLoginFixture(t, userState{})
	f.expectLocked(f.user)
	f.creds.EXPECT().UpdateVerification(inTxMatcher{}, gomock.Any()).Return(nil)
	f.expectLoggedIn()

	if _, err := f.withCode(f.code(t)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCompleteTwoFactorLoginCommand_Execute_CorrectRecoveryCode_ConsumesItAndReturnsRemaining(t *testing.T) {
	f := newTwoFactorLoginFixture(t, userState{failedCount: 2})
	f.expectLocked(f.user)
	want := f.cred.RecoveryCodes()[0]
	f.creds.EXPECT().DeleteRecoveryCode(inTxMatcher{}, f.user.ID(), want).Return(nil)
	saved := f.captureUpdate()
	f.expectLoggedIn()

	// Upper case without the hyphen, as SPEC-016 accepts.
	out, err := f.withRecoveryCode(" " + strings.ToUpper(strings.ReplaceAll(f.recovery[0].Display(), "-", "")) + " ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if out.SecondFactor != authuc.SecondFactorRecoveryCode {
		t.Errorf("SecondFactor = %q, want %q", out.SecondFactor, authuc.SecondFactorRecoveryCode)
	}
	if out.RecoveryCodeRemaining == nil || *out.RecoveryCodeRemaining != twofactorcredential.RecoveryCodeCount-1 {
		t.Errorf("RecoveryCodeRemaining = %v, want %d", out.RecoveryCodeRemaining, twofactorcredential.RecoveryCodeCount-1)
	}
	assertCleared(t, *saved)
}

func TestCompleteTwoFactorLoginCommand_Execute_WrongSecondFactor_CountsFailureAndCommits(t *testing.T) {
	tests := []struct {
		name       string
		submit     func(*testing.T, *twoFactorLoginFixture) (authuc.CompleteTwoFactorLoginOutput, error)
		lastUsed   bool
		wantErr    error
		wantFactor authuc.SecondFactor
	}{
		{
			"wrong authenticator code",
			func(t *testing.T, f *twoFactorLoginFixture) (authuc.CompleteTwoFactorLoginOutput, error) {
				t.Helper()
				return f.withCode(f.wrongCode(t))
			},
			false, twofactorcredential.ErrTotpCodeMismatch, authuc.SecondFactorAuthenticator,
		},
		{
			"code of an already accepted time step",
			func(t *testing.T, f *twoFactorLoginFixture) (authuc.CompleteTwoFactorLoginOutput, error) {
				t.Helper()
				return f.withCode(f.code(t))
			},
			true, twofactorcredential.ErrTotpCodeMismatch, authuc.SecondFactorAuthenticator,
		},
		{
			"malformed authenticator code",
			func(_ *testing.T, f *twoFactorLoginFixture) (authuc.CompleteTwoFactorLoginOutput, error) {
				return f.withCode("12345a")
			},
			false, twofactorcredential.ErrTotpCodeMismatch, authuc.SecondFactorAuthenticator,
		},
		{
			"wrong recovery code",
			func(_ *testing.T, f *twoFactorLoginFixture) (authuc.CompleteTwoFactorLoginOutput, error) {
				return f.withRecoveryCode("zzzzz-zzzzz")
			},
			false, twofactorcredential.ErrRecoveryCodeMismatch, authuc.SecondFactorRecoveryCode,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTwoFactorLoginFixture(t, userState{failedCount: 1})
			if tt.lastUsed {
				f.cred, _ = f.enable(t, twofactortest.Cipher{Current: 1}, twofactortest.Hasher{Current: 1}, f.currentStep())
			}
			f.expectLocked(f.user)
			saved := f.captureUpdate()

			out, err := tt.submit(t, f)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if out.SecondFactor != tt.wantFactor {
				t.Errorf("SecondFactor = %q, want %q", out.SecondFactor, tt.wantFactor)
			}
			if got := (*saved).FailedLoginCount(); got != 2 {
				t.Errorf("saved FailedLoginCount = %d, want 2", got)
			}
			if f.tx.result != nil {
				t.Errorf("transaction result = %v, want commit", f.tx.result)
			}
		})
	}
}

func TestCompleteTwoFactorLoginCommand_Execute_FifthFailure_LocksAndRequestsEmail(t *testing.T) {
	f := newTwoFactorLoginFixture(t, userState{failedCount: 4})
	f.expectLocked(f.user)
	saved := f.captureUpdate()
	notification := f.captureNotification()

	_, err := f.withCode(f.wrongCode(t))

	if !errors.Is(err, twofactorcredential.ErrTotpCodeMismatch) {
		t.Fatalf("error = %v, want ErrTotpCodeMismatch", err)
	}
	if !(*saved).IsLocked(fixedNow) {
		t.Error("saved user is not locked, want locked")
	}
	if got := (*notification).Kind(); got != emailnotification.EmailKindAccountLocked {
		t.Errorf("email kind = %q, want %q", got, emailnotification.EmailKindAccountLocked)
	}
}

// The lock rejects even the right code and leaves the account and the
// challenge as they are, so the strict mocks fail on any write.
func TestCompleteTwoFactorLoginCommand_Execute_LockedAccount_RejectsWithoutChanges(t *testing.T) {
	f := newTwoFactorLoginFixture(t, userState{lockedUntil: new(fixedNow.Add(time.Minute))})
	f.expectLocked(f.user)

	out, err := f.withCode(f.code(t))

	if !errors.Is(err, authuc.ErrAccountLocked) {
		t.Fatalf("error = %v, want ErrAccountLocked", err)
	}
	if out.SecondFactor != authuc.SecondFactorAuthenticator {
		t.Errorf("SecondFactor = %q, want %q", out.SecondFactor, authuc.SecondFactorAuthenticator)
	}
	if f.tx.result != nil {
		t.Errorf("transaction result = %v, want commit", f.tx.result)
	}
}

// A secret that cannot be decrypted is a server failure, not a wrong code, so
// it must not count toward the lock.
func TestCompleteTwoFactorLoginCommand_Execute_DecryptFails_RollsBackWithoutCounting(t *testing.T) {
	f := newTwoFactorLoginFixture(t, userState{})
	enc, kv, err := twofactortest.Cipher{Current: 1}.Encrypt(uuid.New(), f.secret)
	if err != nil {
		t.Fatalf("Encrypt() unexpected error: %v", err)
	}
	if f.cred, err = twofactorcredential.Restore(twofactorcredential.RestoreParams{
		UserID: f.user.ID(), EncryptedSecret: enc, KeyVersion: kv, EnabledAt: fixedNow, CreatedAt: fixedNow,
	}); err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	f.expectLocked(f.user)

	_, err = f.withCode(f.code(t))

	if err == nil || errors.Is(err, twofactorcredential.ErrTotpCodeMismatch) {
		t.Fatalf("error = %v, want a decryption failure", err)
	}
	if f.tx.result == nil {
		t.Error("transaction committed, want rollback")
	}
}

func TestCompleteTwoFactorLoginCommand_Execute_RepositoryFails_RollsBack(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(*twoFactorLoginFixture)
		submit  func(*testing.T, *twoFactorLoginFixture) (authuc.CompleteTwoFactorLoginOutput, error)
	}{
		{
			"saving the accepted step fails",
			func(f *twoFactorLoginFixture) {
				f.creds.EXPECT().UpdateVerification(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
			},
			nil,
		},
		{
			"deleting the used recovery code fails",
			func(f *twoFactorLoginFixture) {
				f.creds.EXPECT().DeleteRecoveryCode(inTxMatcher{}, f.user.ID(), gomock.Any()).Return(errDBFailure)
			},
			func(_ *testing.T, f *twoFactorLoginFixture) (authuc.CompleteTwoFactorLoginOutput, error) {
				return f.withRecoveryCode(f.recovery[0].Display())
			},
		},
		{
			"deleting the challenge fails",
			func(f *twoFactorLoginFixture) {
				f.creds.EXPECT().UpdateVerification(inTxMatcher{}, gomock.Any()).Return(nil)
				f.challenges.EXPECT().Delete(inTxMatcher{}, f.token.Hash()).Return(errDBFailure)
			},
			nil,
		},
		{
			"creating the session fails",
			func(f *twoFactorLoginFixture) {
				f.creds.EXPECT().UpdateVerification(inTxMatcher{}, gomock.Any()).Return(nil)
				f.challenges.EXPECT().Delete(inTxMatcher{}, f.token.Hash()).Return(nil)
				f.sessions.EXPECT().Create(inTxMatcher{}, f.user.ID(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errDBFailure)
			},
			nil,
		},
		{
			caseCountingFailureFails,
			func(f *twoFactorLoginFixture) {
				f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
			},
			func(t *testing.T, f *twoFactorLoginFixture) (authuc.CompleteTwoFactorLoginOutput, error) {
				t.Helper()
				return f.withCode(f.wrongCode(t))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTwoFactorLoginFixture(t, userState{})
			f.expectLocked(f.user)
			tt.prepare(f)
			submit := tt.submit
			if submit == nil {
				submit = func(t *testing.T, f *twoFactorLoginFixture) (authuc.CompleteTwoFactorLoginOutput, error) {
					t.Helper()
					return f.withCode(f.code(t))
				}
			}

			_, err := submit(t, f)

			if !errors.Is(err, errDBFailure) {
				t.Fatalf("error = %v, want %v", err, errDBFailure)
			}
			if !errors.Is(f.tx.result, errDBFailure) {
				t.Errorf("transaction result = %v, want rollback", f.tx.result)
			}
		})
	}
}
