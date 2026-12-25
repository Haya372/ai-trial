package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	registrationmock "github.com/Haya372/ai-trial/backend/domain/totpregistration/generated"
	challengemock "github.com/Haya372/ai-trial/backend/domain/twofactorchallenge/generated"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	credentialmock "github.com/Haya372/ai-trial/backend/domain/twofactorcredential/generated"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

// fixedNow is 2024-01-01 00:00 UTC, so the email shows 09:00 JST.
const wantDisabledAt = "2024-01-01 09:00 JST"

type disableTwoFactorFixture struct {
	*loginFixture

	creds      *credentialmock.MockRepository
	regs       *registrationmock.MockRepository
	challenges *challengemock.MockRepository
	cmd        *authuc.DisableTwoFactorCommand
	user       user.User
	sess       session.Session
	secret     totp.Secret
	cred       twofactorcredential.TwoFactorCredential
	recovery   []twofactorcredential.PlainRecoveryCode
}

// newDisableTwoFactorFixture signs in a user in state s whose two-factor
// authentication is enabled. Its strict mocks fail on any repository call the
// test does not expect.
func newDisableTwoFactorFixture(t *testing.T, s userState) *disableTwoFactorFixture {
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
	cipher := twofactortest.Cipher{Current: 1}
	hasher := twofactortest.Hasher{Current: 1}
	d := &disableTwoFactorFixture{
		loginFixture: f,
		creds:        credentialmock.NewMockRepository(ctrl),
		regs:         registrationmock.NewMockRepository(ctrl),
		challenges:   challengemock.NewMockRepository(ctrl),
		user:         f.user(t, uuid.New(), s),
	}
	d.cmd = authuc.NewDisableTwoFactorCommand(authuc.DisableTwoFactorDeps{
		Users: f.users, Credentials: d.creds, Registrations: d.regs, Challenges: d.challenges,
		Notifications: f.notifs, Tx: f.tx, Clock: testutil.FixedClock{Time: fixedNow},
		Templates: registry, Origin: origin, Cipher: cipher, Hasher: hasher,
	})
	d.sess = sessiontest.New(t, uuid.New(), d.user.ID(), session.ExpiresAt(fixedNow))
	if d.secret, err = totp.GenerateSecret(); err != nil {
		t.Fatalf("GenerateSecret() unexpected error: %v", err)
	}
	d.cred, d.recovery = d.enable(t, cipher, hasher, 0)
	return d
}

func (f *disableTwoFactorFixture) enable(
	t *testing.T, cipher twofactortest.Cipher, hasher twofactortest.Hasher, lastUsed int64,
) (twofactorcredential.TwoFactorCredential, []twofactorcredential.PlainRecoveryCode) {
	t.Helper()
	enc, kv, err := cipher.Encrypt(f.user.ID(), f.secret)
	if err != nil {
		t.Fatalf("Encrypt() unexpected error: %v", err)
	}
	c, codes, err := twofactorcredential.Enable(twofactorcredential.EnableParams{
		UserID: f.user.ID(), EncryptedSecret: enc, KeyVersion: kv, LastUsedTimeStep: lastUsed, Now: fixedNow,
	}, hasher)
	if err != nil {
		t.Fatalf("Enable() unexpected error: %v", err)
	}
	return c, codes
}

func (f *disableTwoFactorFixture) code(t *testing.T) string {
	t.Helper()
	code, err := pqtotp.GenerateCodeCustom(f.secret.Base32(), fixedNow, pqtotp.ValidateOpts{
		Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom() unexpected error: %v", err)
	}
	return code
}

// wrongCode differs from every code accepted around fixedNow.
func (f *disableTwoFactorFixture) wrongCode(t *testing.T) string {
	t.Helper()
	accepted := map[string]bool{}
	for offset := -1; offset <= 1; offset++ {
		code, err := pqtotp.GenerateCodeCustom(
			f.secret.Base32(), fixedNow.Add(time.Duration(offset)*totp.PeriodSeconds*time.Second),
			pqtotp.ValidateOpts{Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1},
		)
		if err != nil {
			t.Fatalf("GenerateCodeCustom() unexpected error: %v", err)
		}
		accepted[code] = true
	}
	for _, c := range []string{"000000", "111111", "222222", "333333"} {
		if !accepted[c] {
			return c
		}
	}
	t.Fatal("no wrong code found")
	return ""
}

// codeOf picks the code a case submits.
type codeOf func(*testing.T, *disableTwoFactorFixture) string

func rightCodeOf(t *testing.T, f *disableTwoFactorFixture) string {
	t.Helper()
	return f.code(t)
}

func wrongCodeOf(t *testing.T, f *disableTwoFactorFixture) string {
	t.Helper()
	return f.wrongCode(t)
}

func fixedCode(code string) codeOf {
	return func(*testing.T, *disableTwoFactorFixture) string { return code }
}

func (f *disableTwoFactorFixture) ssoSession(t *testing.T) {
	t.Helper()
	s, err := session.New(uuid.New(), f.user.ID(), session.ExpiresAt(fixedNow), session.IssuedViaSSO)
	if err != nil {
		t.Fatalf("session.New() unexpected error: %v", err)
	}
	f.sess = s
}

// expectLocked expects the users row lock returning u and, when it succeeds,
// the credential row lock returning f.cred.
func (f *disableTwoFactorFixture) expectLocked(u user.User) {
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(u, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.cred, nil)
}

// expectDisabled expects every write of a successful disablement and returns
// the saved user and the requested email.
func (f *disableTwoFactorFixture) expectDisabled() (*user.User, *emailnotification.EmailNotification) {
	f.creds.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)
	f.regs.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)
	f.challenges.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)
	return f.captureUpdate(), f.captureNotification()
}

func (f *disableTwoFactorFixture) execute(password, code string) (authuc.SecondFactor, error) {
	return f.cmd.Execute(context.Background(), authuc.DisableTwoFactorInput{
		User: f.user, Session: f.sess, Password: password, Code: code,
	})
}

func TestDisableTwoFactorCommand_Execute_CorrectPasswordAndCode_Disables(t *testing.T) {
	tests := []struct {
		name string
		code codeOf
		want authuc.SecondFactor
	}{
		{
			"authenticator code with surrounding spaces",
			func(t *testing.T, f *disableTwoFactorFixture) string {
				t.Helper()
				return " " + f.code(t) + " "
			},
			authuc.SecondFactorAuthenticator,
		},
		{
			"authenticator code split by a space, as apps show it",
			func(t *testing.T, f *disableTwoFactorFixture) string {
				t.Helper()
				c := f.code(t)
				return c[:3] + " " + c[3:]
			},
			authuc.SecondFactorAuthenticator,
		},
		{
			"authenticator code split by a hyphen",
			func(t *testing.T, f *disableTwoFactorFixture) string {
				t.Helper()
				c := f.code(t)
				return c[:3] + "-" + c[3:]
			},
			authuc.SecondFactorAuthenticator,
		},
		{
			"recovery code, upper case without the hyphen",
			func(_ *testing.T, f *disableTwoFactorFixture) string {
				d := f.recovery[3].Display()
				return " " + strings.ToUpper(d[:5]+d[6:]) + " "
			},
			authuc.SecondFactorRecoveryCode,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newDisableTwoFactorFixture(t, userState{failedCount: 4})
			f.expectLocked(f.user)
			updated, notification := f.expectDisabled()

			got, err := f.execute(testPassword, tt.code(t, f))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("SecondFactor = %q, want %q", got, tt.want)
			}
			assertCleared(t, *updated)
			assertDisabledEmail(t, *notification)
			if f.tx.calls != 1 || f.tx.result != nil {
				t.Errorf("RunInTx calls = %d, result = %v, want one committed transaction", f.tx.calls, f.tx.result)
			}
		})
	}
}

// An SSO session proves the second factor through the IdP, so only the
// password is checked (SPEC-016).
func TestDisableTwoFactorCommand_Execute_SSOSession_ChecksPasswordOnly(t *testing.T) {
	f := newDisableTwoFactorFixture(t, userState{lockedUntil: new(fixedNow.Add(-time.Minute))})
	f.ssoSession(t)
	f.expectLocked(f.user)
	updated, notification := f.expectDisabled()

	got, err := f.execute(testPassword, "not a code")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != authuc.SecondFactorPasswordOnly {
		t.Errorf("SecondFactor = %q, want %q", got, authuc.SecondFactorPasswordOnly)
	}
	assertCleared(t, *updated)
	assertDisabledEmail(t, *notification)
}

func TestDisableTwoFactorCommand_Execute_EmptyPassword_ReturnsValidationErrorWithoutLocking(t *testing.T) {
	f := newDisableTwoFactorFixture(t, userState{})

	_, err := f.execute("", f.code(t))

	if _, ok := errors.AsType[*domain.ValidationError](err); !ok {
		t.Fatalf("error = %v, want *domain.ValidationError", err)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx calls = %d, want 0", f.tx.calls)
	}
}

// Another tab disabled it first: nothing is compared or counted (SPEC-016).
func TestDisableTwoFactorCommand_Execute_NotEnabled_ReturnsConflictWithoutCounting(t *testing.T) {
	f := newDisableTwoFactorFixture(t, userState{})
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).
		Return(nil, twofactorcredential.ErrTwoFactorNotEnabled)

	_, err := f.execute(wrongPassword, f.wrongCode(t))

	if !errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled) {
		t.Fatalf("error = %v, want ErrTwoFactorNotEnabled", err)
	}
	if !errors.Is(f.tx.result, twofactorcredential.ErrTwoFactorNotEnabled) {
		t.Errorf("transaction result = %v, want rollback", f.tx.result)
	}
}

// Neither a locked account nor a password reset during the comparison changes
// the account, even with the right password and code (SPEC-011).
func TestDisableTwoFactorCommand_Execute_LockedOrPasswordChanged_RejectsWithoutCounting(t *testing.T) {
	tests := []struct {
		name    string
		current userState
		want    error
	}{
		{"locked", userState{lockedUntil: new(fixedNow.Add(time.Minute))}, authuc.ErrAccountLocked},
		{"password reset after the comparison", userState{password: wrongPassword}, user.ErrPasswordMismatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newDisableTwoFactorFixture(t, userState{})
			current := f.loginFixture.user(t, f.user.ID(), tt.current)
			f.expectLocked(current)

			_, err := f.execute(testPassword, f.code(t))

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestDisableTwoFactorCommand_Execute_WrongPasswordOrCode_CountsOneFailure(t *testing.T) {
	tests := []struct {
		name     string
		sso      bool
		password string
		code     codeOf
		want     error
	}{
		{"wrong password and code", false, wrongPassword, wrongCodeOf, user.ErrPasswordMismatch},
		{"wrong password in an SSO session", true, wrongPassword, rightCodeOf, user.ErrPasswordMismatch},
		{"malformed password", false, "short", rightCodeOf, user.ErrPasswordMismatch},
		{"wrong authenticator code", false, testPassword, wrongCodeOf, twofactorcredential.ErrTotpCodeMismatch},
		{"empty code", false, testPassword, fixedCode(""), twofactorcredential.ErrRecoveryCodeMismatch},
		{"wrong recovery code", false, testPassword, fixedCode("abcde-fghjk"), twofactorcredential.ErrRecoveryCodeMismatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newDisableTwoFactorFixture(t, userState{failedCount: 2})
			if tt.sso {
				f.ssoSession(t)
			}
			f.expectLocked(f.user)
			updated := f.captureUpdate()

			_, err := f.execute(tt.password, tt.code(t, f))

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if got := (*updated).FailedLoginCount(); got != 3 {
				t.Errorf("FailedLoginCount() = %d, want 3", got)
			}
			if f.tx.result != nil {
				t.Errorf("transaction result = %v, want the counted failure committed", f.tx.result)
			}
		})
	}
}

// A code accepted before cannot be used again (SPEC-016).
func TestDisableTwoFactorCommand_Execute_ReusedCode_CountsFailure(t *testing.T) {
	f := newDisableTwoFactorFixture(t, userState{})
	f.cred, _ = f.enable(t, twofactortest.Cipher{Current: 1}, twofactortest.Hasher{Current: 1}, totp.TimeStepAt(fixedNow))
	f.expectLocked(f.user)
	updated := f.captureUpdate()

	_, err := f.execute(testPassword, f.code(t))

	if !errors.Is(err, twofactorcredential.ErrTotpCodeMismatch) {
		t.Fatalf("error = %v, want ErrTotpCodeMismatch", err)
	}
	if got := (*updated).FailedLoginCount(); got != 1 {
		t.Errorf("FailedLoginCount() = %d, want 1", got)
	}
}

func TestDisableTwoFactorCommand_Execute_FifthFailure_LocksAndRequestsLockEmail(t *testing.T) {
	f := newDisableTwoFactorFixture(t, userState{failedCount: user.MaxFailedLoginAttempts - 1})
	f.expectLocked(f.user)
	updated := f.captureUpdate()
	notification := f.captureNotification()

	_, err := f.execute(testPassword, f.wrongCode(t))

	if !errors.Is(err, twofactorcredential.ErrTotpCodeMismatch) {
		t.Fatalf("error = %v, want ErrTotpCodeMismatch", err)
	}
	if !(*updated).IsLocked(fixedNow) {
		t.Error("account is not locked after the fifth failure")
	}
	if got := (*notification).Kind(); got != emailnotification.EmailKindAccountLocked {
		t.Errorf("email kind = %q, want %q", got, emailnotification.EmailKindAccountLocked)
	}
}

func TestDisableTwoFactorCommand_Execute_DeleteFails_RollsBack(t *testing.T) {
	f := newDisableTwoFactorFixture(t, userState{})
	f.expectLocked(f.user)
	f.creds.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(errDBFailure)

	_, err := f.execute(testPassword, f.code(t))

	if !errors.Is(err, errDBFailure) {
		t.Fatalf("error = %v, want %v", err, errDBFailure)
	}
	if !errors.Is(f.tx.result, errDBFailure) {
		t.Errorf("transaction result = %v, want rollback", f.tx.result)
	}
}

// A secret that cannot be decrypted is a server failure, not a wrong code, so
// it must not count toward the lock.
func TestDisableTwoFactorCommand_Execute_DecryptFails_RollsBackWithoutCounting(t *testing.T) {
	f := newDisableTwoFactorFixture(t, userState{})
	enc, kv, err := twofactortest.Cipher{Current: 1}.Encrypt(uuid.New(), f.secret)
	if err != nil {
		t.Fatalf("Encrypt() unexpected error: %v", err)
	}
	if f.cred, err = twofactorcredential.Restore(twofactorcredential.RestoreParams{
		UserID: f.user.ID(), EncryptedSecret: enc, KeyVersion: kv, EnabledAt: fixedNow, CreatedAt: fixedNow,
	}); err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.cred, nil)

	_, err = f.execute(testPassword, f.code(t))

	if err == nil || errors.Is(err, twofactorcredential.ErrTotpCodeMismatch) {
		t.Fatalf("error = %v, want a decryption failure", err)
	}
	if f.tx.result == nil {
		t.Error("transaction committed, want rollback")
	}
}

func TestDisableTwoFactorCommand_Execute_UserDeletedBeforeLock_ReturnsUserNotFound(t *testing.T) {
	f := newDisableTwoFactorFixture(t, userState{})
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, user.ErrUserNotFound)

	_, err := f.execute(testPassword, f.code(t))

	if !errors.Is(err, user.ErrUserNotFound) {
		t.Fatalf("error = %v, want ErrUserNotFound", err)
	}
}

func assertCleared(t *testing.T, u user.User) {
	t.Helper()
	if got := u.FailedLoginCount(); got != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", got)
	}
	if got := u.LockedUntil(); got != nil {
		t.Errorf("LockedUntil() = %v, want nil", got)
	}
}

func assertDisabledEmail(t *testing.T, n emailnotification.EmailNotification) {
	t.Helper()
	if got := n.Kind(); got != emailnotification.EmailKindTwoFactorDisabled {
		t.Errorf("email kind = %q, want %q", got, emailnotification.EmailKindTwoFactorDisabled)
	}
	params := n.TemplateParams().Values()
	if got := params[emailnotification.ParamDisabledAt]; got != wantDisabledAt {
		t.Errorf("disabledAt = %q, want %q", got, wantDisabledAt)
	}
	if got := params[emailnotification.ParamResetRequestURL]; got != wantResetRequestURL {
		t.Errorf("resetRequestUrl = %q, want %q", got, wantResetRequestURL)
	}
}
