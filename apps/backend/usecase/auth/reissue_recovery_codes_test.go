package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	tfcmock "github.com/Haya372/ai-trial/backend/domain/twofactorcredential/generated"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

// reissueFixture holds the dependencies for ReissueRecoveryCodesCommand tests.
type reissueFixture struct {
	*loginFixture

	creds  *tfcmock.MockRepository
	cmd    *authuc.ReissueRecoveryCodesCommand
	user   user.User
	secret totp.Secret
	cipher twofactortest.Cipher
	hasher twofactortest.Hasher
}

func newReissueFixture(t *testing.T, s userState) *reissueFixture {
	t.Helper()
	f := newLoginFixture(t)
	ctrl := gomock.NewController(t)
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry() unexpected error: %v", err)
	}
	origin, err := authuc.NewWebAppOrigin(loginTestOrigin)
	if err != nil {
		t.Fatalf("NewWebAppOrigin() unexpected error: %v", err)
	}
	creds := tfcmock.NewMockRepository(ctrl)
	secret, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret() unexpected error: %v", err)
	}
	cipher := twofactortest.Cipher{Current: 1}
	hasher := twofactortest.Hasher{Current: 1}
	u := f.user(t, uuid.New(), s)
	return &reissueFixture{
		loginFixture: f,
		creds:        creds,
		cmd: authuc.NewReissueRecoveryCodesCommand(
			f.users, creds, f.notifs, f.tx,
			testutil.FixedClock{Time: fixedNow}, cipher, hasher, registry, origin,
		),
		user:   u,
		secret: secret,
		cipher: cipher,
		hasher: hasher,
	}
}

// newEnabledCredential builds a TwoFactorCredential for f.user with the given
// lastUsedTimeStep.
func (f *reissueFixture) newEnabledCredential(t *testing.T, lastUsedStep int64) tfc.TwoFactorCredential {
	t.Helper()
	enc, kv, err := f.cipher.Encrypt(f.user.ID(), f.secret)
	if err != nil {
		t.Fatal(err)
	}
	cred, _, err := tfc.Enable(tfc.EnableParams{
		UserID: f.user.ID(), EncryptedSecret: enc, KeyVersion: kv,
		LastUsedTimeStep: lastUsedStep, Now: fixedNow.Add(-time.Hour),
	}, f.hasher)
	if err != nil {
		t.Fatalf("Enable() unexpected error: %v", err)
	}
	return cred
}

// currentCode generates the TOTP code for the current time step (fixedNow).
func (f *reissueFixture) currentCode(t *testing.T) string {
	t.Helper()
	code, err := pqtotp.GenerateCodeCustom(f.secret.Base32(), fixedNow, pqtotp.ValidateOpts{
		Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom() unexpected error: %v", err)
	}
	return code
}

func (f *reissueFixture) execute(password, code string) (authuc.ReissueRecoveryCodesOutput, error) {
	return f.cmd.Execute(context.Background(), authuc.ReissueRecoveryCodesInput{
		User:     f.user,
		Password: password,
		Code:     code,
	})
}

// --- Empty inputs ---

func TestReissueRecoveryCodesCommand_Execute_EmptyPassword_ReturnsValidationErrorWithoutDetails(t *testing.T) {
	f := newReissueFixture(t, userState{})
	code := f.currentCode(t)

	var ve *domain.ValidationError
	_, err := f.execute("", code)
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	if len(ve.Details) != 0 {
		t.Errorf("Details = %v, want none", ve.Details)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
	}
}

func TestReissueRecoveryCodesCommand_Execute_EmptyCode_ReturnsValidationErrorWithoutDetails(t *testing.T) {
	f := newReissueFixture(t, userState{})

	var ve *domain.ValidationError
	_, err := f.execute(testPassword, "")
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	if len(ve.Details) != 0 {
		t.Errorf("Details = %v, want none", ve.Details)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
	}
}

// --- Two-factor not enabled ---

func TestReissueRecoveryCodesCommand_Execute_TwoFactorNotEnabled_ReturnsErrTwoFactorNotEnabled(t *testing.T) {
	for _, password := range []string{testPassword, wrongPassword} {
		t.Run(password, func(t *testing.T) {
			f := newReissueFixture(t, userState{})
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
			f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, tfc.ErrTwoFactorNotEnabled)

			_, err := f.execute(password, "000000")
			if !errors.Is(err, tfc.ErrTwoFactorNotEnabled) {
				t.Errorf("error = %v, want ErrTwoFactorNotEnabled", err)
			}
			// Failure count must not change and no email is queued.
			if f.tx.result != nil {
				t.Errorf("transaction returned %v, want nil so it commits without writes", f.tx.result)
			}
		})
	}
}

// --- Account locked ---

func TestReissueRecoveryCodesCommand_Execute_Locked_RejectsWithoutChanges(t *testing.T) {
	f := newReissueFixture(t, userState{failedCount: 2, lockedUntil: new(fixedNow.Add(time.Second))})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)

	code := f.currentCode(t)
	_, err := f.execute(testPassword, code)
	if !errors.Is(err, authuc.ErrAccountLocked) {
		t.Errorf("error = %v, want ErrAccountLocked", err)
	}
	if f.tx.result != nil {
		t.Errorf("transaction returned %v, want nil", f.tx.result)
	}
}

// --- Password changed during comparison ---

func TestReissueRecoveryCodesCommand_Execute_PasswordChangedDuringComparison_RejectsWithoutChanges(t *testing.T) {
	f := newReissueFixture(t, userState{})
	// The locked row holds a different password hash than what RequireAuth resolved.
	changedUser := f.loginFixture.user(t, f.user.ID(), userState{password: wrongPassword})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(changedUser, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)

	code := f.currentCode(t)
	_, err := f.execute(testPassword, code)
	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("error = %v, want ErrPasswordMismatch", err)
	}
}

// --- Wrong password ---

func TestReissueRecoveryCodesCommand_Execute_WrongPassword_CountsFailureAndCommits(t *testing.T) {
	f := newReissueFixture(t, userState{failedCount: 1})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	updated := f.captureUpdate()

	code := f.currentCode(t)
	_, err := f.execute(wrongPassword, code)
	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("error = %v, want ErrPasswordMismatch", err)
	}
	if got := (*updated).FailedLoginCount(); got != 2 {
		t.Errorf("FailedLoginCount() = %d, want 2", got)
	}
	if f.tx.result != nil {
		t.Errorf("transaction returned %v, want nil so the failure count commits", f.tx.result)
	}
}

func TestReissueRecoveryCodesCommand_Execute_FifthWrongPassword_LocksAndRequestsEmail(t *testing.T) {
	f := newReissueFixture(t, userState{failedCount: 3})
	lockedUser := f.loginFixture.user(t, f.user.ID(), userState{failedCount: user.MaxFailedLoginAttempts - 1})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(lockedUser, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	updated := f.captureUpdate()
	notification := f.captureNotification()

	code := f.currentCode(t)
	_, err := f.execute(wrongPassword, code)
	if !errors.Is(err, user.ErrPasswordMismatch) {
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
	if got := n.TemplateParams().Values()["resetRequestUrl"]; got != wantResetRequestURL {
		t.Errorf("resetRequestUrl = %q, want %q", got, wantResetRequestURL)
	}
}

// --- Wrong TOTP code ---

func TestReissueRecoveryCodesCommand_Execute_WrongCode_CountsFailureAndCommits(t *testing.T) {
	f := newReissueFixture(t, userState{failedCount: 1})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	updated := f.captureUpdate()

	_, err := f.execute(testPassword, "000000")
	if !errors.Is(err, tfc.ErrTotpCodeMismatch) {
		t.Fatalf("error = %v, want ErrTotpCodeMismatch", err)
	}
	if got := (*updated).FailedLoginCount(); got != 2 {
		t.Errorf("FailedLoginCount() = %d, want 2", got)
	}
	if f.tx.result != nil {
		t.Errorf("transaction returned %v, want nil so the failure count commits", f.tx.result)
	}
}

func TestReissueRecoveryCodesCommand_Execute_ReuseCode_CountsFailureAndCommits(t *testing.T) {
	// A code at a step <= lastUsedTimeStep is treated as a replay and rejected.
	f := newReissueFixture(t, userState{})
	currentStep := totp.TimeStepAt(fixedNow)
	// lastUsedStep = current → no step in the ±1 window is accepted.
	cred := f.newEnabledCredential(t, currentStep)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	updated := f.captureUpdate()

	code := f.currentCode(t)
	_, err := f.execute(testPassword, code)
	if !errors.Is(err, tfc.ErrTotpCodeMismatch) {
		t.Fatalf("error = %v, want ErrTotpCodeMismatch", err)
	}
	if got := (*updated).FailedLoginCount(); got != 1 {
		t.Errorf("FailedLoginCount() = %d, want 1", got)
	}
	if f.tx.result != nil {
		t.Errorf("transaction returned %v, want nil so the failure count commits", f.tx.result)
	}
}

func TestReissueRecoveryCodesCommand_Execute_MalformedCode_CountsFailureAndCommits(t *testing.T) {
	// A syntactically invalid code (e.g. not 6 digits) is not rejected early;
	// it fails VerifyCode like any wrong code and counts the failure.
	f := newReissueFixture(t, userState{})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	updated := f.captureUpdate()

	_, err := f.execute(testPassword, "abc")
	if !errors.Is(err, tfc.ErrTotpCodeMismatch) {
		t.Fatalf("error = %v, want ErrTotpCodeMismatch", err)
	}
	if got := (*updated).FailedLoginCount(); got != 1 {
		t.Errorf("FailedLoginCount() = %d, want 1", got)
	}
}

func TestReissueRecoveryCodesCommand_Execute_BothPasswordAndCodeWrong_CountsOnce(t *testing.T) {
	// Even when both password and code are wrong, failure is counted once.
	f := newReissueFixture(t, userState{})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	updated := f.captureUpdate()

	_, err := f.execute(wrongPassword, "000000")
	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("error = %v, want ErrPasswordMismatch (password checked first)", err)
	}
	if got := (*updated).FailedLoginCount(); got != 1 {
		t.Errorf("FailedLoginCount() = %d, want 1", got)
	}
}

// --- Success ---

func TestReissueRecoveryCodesCommand_Execute_Success_Returns10Codes(t *testing.T) {
	f := newReissueFixture(t, userState{})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	f.creds.EXPECT().UpdateVerification(inTxMatcher{}, gomock.Any()).Return(nil)
	f.creds.EXPECT().ReplaceRecoveryCodes(inTxMatcher{}, gomock.Any()).Return(nil)
	notification := f.captureNotification()

	code := f.currentCode(t)
	out, err := f.execute(testPassword, code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.RecoveryCodes) != tfc.RecoveryCodeCount {
		t.Errorf("len(RecoveryCodes) = %d, want %d", len(out.RecoveryCodes), tfc.RecoveryCodeCount)
	}
	for i, p := range out.RecoveryCodes {
		if p.Display() == "" {
			t.Errorf("RecoveryCodes[%d].Display() is empty", i)
		}
	}
	n := *notification
	if n.Kind() != emailnotification.EmailKindTwoFactorRecoveryCodesReissued {
		t.Errorf("Kind() = %q, want %q", n.Kind(), emailnotification.EmailKindTwoFactorRecoveryCodesReissued)
	}
	if n.UserID() != f.user.ID() {
		t.Errorf("UserID() = %v, want %v", n.UserID(), f.user.ID())
	}
	params := n.TemplateParams().Values()
	if params["reissuedAt"] == "" {
		t.Error("reissuedAt param is empty")
	}
	if got := params["resetRequestUrl"]; got != wantResetRequestURL {
		t.Errorf("resetRequestUrl = %q, want %q", got, wantResetRequestURL)
	}
}

func TestReissueRecoveryCodesCommand_Execute_Success_UpdatesVerificationAndReplaceCodes(t *testing.T) {
	f := newReissueFixture(t, userState{})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	var updatedCred tfc.TwoFactorCredential
	f.creds.EXPECT().UpdateVerification(inTxMatcher{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, c tfc.TwoFactorCredential) error {
			updatedCred = c
			return nil
		})
	var replacedCred tfc.TwoFactorCredential
	f.creds.EXPECT().ReplaceRecoveryCodes(inTxMatcher{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, c tfc.TwoFactorCredential) error {
			replacedCred = c
			return nil
		})
	f.captureNotification()

	code := f.currentCode(t)
	_, err := f.execute(testPassword, code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantStep := totp.TimeStepAt(fixedNow)
	if updatedCred.LastUsedTimeStep() <= 0 {
		t.Error("UpdateVerification: LastUsedTimeStep not set")
	}
	got := updatedCred.LastUsedTimeStep()
	if got != wantStep && got != wantStep-1 && got != wantStep+1 {
		t.Errorf("UpdateVerification: LastUsedTimeStep = %d, want around %d", got, wantStep)
	}
	if n := len(replacedCred.RecoveryCodes()); n != tfc.RecoveryCodeCount {
		t.Errorf("ReplaceRecoveryCodes: len(RecoveryCodes()) = %d, want %d", n, tfc.RecoveryCodeCount)
	}
}

func TestReissueRecoveryCodesCommand_Execute_Success_ClearsLoginFailures(t *testing.T) {
	f := newReissueFixture(t, userState{failedCount: 3})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	f.creds.EXPECT().UpdateVerification(inTxMatcher{}, gomock.Any()).Return(nil)
	f.creds.EXPECT().ReplaceRecoveryCodes(inTxMatcher{}, gomock.Any()).Return(nil)
	updated := f.captureUpdate()
	f.captureNotification()

	code := f.currentCode(t)
	_, err := f.execute(testPassword, code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := (*updated).FailedLoginCount(); got != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", got)
	}
	if got := (*updated).LockedUntil(); got != nil {
		t.Errorf("LockedUntil() = %v, want nil", got)
	}
}

func TestReissueRecoveryCodesCommand_Execute_Success_NoFailures_SkipsUserUpdate(t *testing.T) {
	// No user.Update call when FailedLoginCount == 0 and LockedUntil == nil.
	f := newReissueFixture(t, userState{})
	cred := f.newEnabledCredential(t, 0)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
	f.creds.EXPECT().UpdateVerification(inTxMatcher{}, gomock.Any()).Return(nil)
	f.creds.EXPECT().ReplaceRecoveryCodes(inTxMatcher{}, gomock.Any()).Return(nil)
	f.captureNotification()
	// If users.Update were called, the strict mock would fail because there is
	// no EXPECT() set for it.

	code := f.currentCode(t)
	if _, err := f.execute(testPassword, code); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// --- Repository errors ---

func TestReissueRecoveryCodesCommand_Execute_RepositoryErrors_RollBack(t *testing.T) {
	codeConst := "000000"
	tests := []struct {
		name     string
		state    userState
		password string
		setup    func(f *reissueFixture)
		want     error
	}{
		{caseUserDeletedBeforeLock, userState{}, testPassword, func(f *reissueFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, user.ErrUserNotFound)
		}, user.ErrUserNotFound},
		{caseRowLockFails, userState{}, testPassword, func(f *reissueFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, errDBFailure)
		}, errDBFailure},
		{"credential lock fails", userState{}, testPassword, func(f *reissueFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
			f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, errDBFailure)
		}, errDBFailure},
		{caseCountingFailureFails, userState{}, wrongPassword, func(f *reissueFixture) {
			cred := f.newEnabledCredential(t, 0)
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
			f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{caseRequestingEmailFails, userState{failedCount: 4}, wrongPassword, func(f *reissueFixture) {
			lockedUser := f.loginFixture.user(t, f.user.ID(), userState{failedCount: user.MaxFailedLoginAttempts - 1})
			cred := f.newEnabledCredential(t, 0)
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(lockedUser, nil)
			f.creds.EXPECT().FindByUserIDForUpdate(inTxMatcher{}, f.user.ID()).Return(cred, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newReissueFixture(t, tt.state)
			tt.setup(f)

			_, err := f.execute(tt.password, codeConst)
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if f.tx.result == nil {
				t.Error("transaction returned nil, want an error so it rolls back")
			}
		})
	}
}
