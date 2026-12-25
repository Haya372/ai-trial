package sso_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
)

const linkTestWrongCode = "000000"

func (f *linkFixture) credential(t *testing.T, lastUsedStep int64) tfc.TwoFactorCredential {
	t.Helper()
	enc, kv, err := f.cipher.Encrypt(f.userID, f.secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	c, _, err := tfc.Enable(tfc.EnableParams{
		UserID: f.userID, EncryptedSecret: enc, KeyVersion: kv,
		LastUsedTimeStep: lastUsedStep, Now: linkNow.Add(-time.Hour),
	}, twofactortest.Hasher{Current: 1})
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	return c
}

func (f *linkFixture) currentCode(t *testing.T) string {
	t.Helper()
	return f.codeAt(t, linkNow)
}

func (f *linkFixture) codeAt(t *testing.T, at time.Time) string {
	t.Helper()
	code, err := pqtotp.GenerateCodeCustom(f.secret.Base32(), at, pqtotp.ValidateOpts{
		Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom: %v", err)
	}
	return code
}

// skipIfWrongCodeAccepted skips when the random secret happens to accept the
// wrong code, as the steps before and after the current one are accepted too.
func (f *linkFixture) skipIfWrongCodeAccepted(t *testing.T) {
	t.Helper()
	for _, d := range []time.Duration{-totp.PeriodSeconds * time.Second, 0, totp.PeriodSeconds * time.Second} {
		if f.codeAt(t, linkNow.Add(d)) == linkTestWrongCode {
			t.Skip("the secret accepts the wrong code")
		}
	}
}

// expectTwoFactorLocks locks the rows of an account with two-factor
// authentication enabled.
func (f *linkFixture) expectTwoFactorLocks(u user.User, cred tfc.TwoFactorCredential) {
	f.expectUserAndRequestLocks(u)
	f.creds.EXPECT().FindByUserIDForUpdate(inSSOTxMatcher{}, f.userID).Return(cred, nil)
}

func (f *linkFixture) captureUserUpdate() *user.User {
	var updated user.User
	f.userRepo.EXPECT().Update(inSSOTxMatcher{}, gomock.Any()).DoAndReturn(func(_ context.Context, u user.User) error {
		updated = u
		return nil
	})
	return &updated
}

func TestLinkIdentityCommand_Execute_TwoFactorDisabled_IgnoresCode(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)
	f.expectPreTxLookups(t, u)
	f.expectTxLocks(t, u)
	f.idRepo.EXPECT().Create(inSSOTxMatcher{}, gomock.Any()).Return(nil)
	f.linkRepo.EXPECT().DeleteByTokenHash(inSSOTxMatcher{}, f.token.Hash()).Return(nil)
	captureSessionCreateSSO(f.sessRepo, f.userID, linkNow)

	out, err := f.executeWithCode(linkTestPassword, linkTestWrongCode)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Auth == nil {
		t.Fatal("Auth = nil, want the session")
	}
}

// The missing code asks the page to show the code input, so it is answered
// before the password and the lock are judged, and nothing is counted. The
// user and credential mocks expect no writes.
func TestLinkIdentityCommand_Execute_TwoFactorEnabled_MissingCode_ReturnsTwoFactorRequired(t *testing.T) {
	lockedUntil := linkNow.Add(time.Minute)
	tests := []struct {
		name        string
		code        string
		password    string
		lockedUntil *time.Time
	}{
		{name: "empty", code: "", password: linkTestPassword},
		{name: "blank", code: "  ", password: linkTestPassword},
		{name: "wrong password", code: "", password: "WrongPass1!"},
		{name: "locked", code: "", password: linkTestPassword, lockedUntil: &lockedUntil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLinkFixture(t)
			u := f.storedUser(t, 1, tt.lockedUntil)
			f.expectPreTxLookups(t, u)
			f.expectTwoFactorLocks(u, f.credential(t, 0))

			out, err := f.executeWithCode(tt.password, tt.code)

			if !errors.Is(err, sso.ErrLinkTwoFactorRequired) {
				t.Fatalf("expected ErrLinkTwoFactorRequired, got %v", err)
			}
			if out.Provider != linkTestProvider {
				t.Errorf("Provider = %q, want %q", out.Provider, linkTestProvider)
			}
		})
	}
}

// The code is not verified while locked, so nothing is written.
func TestLinkIdentityCommand_Execute_TwoFactorEnabled_Locked_ReturnsLockedWithoutCounting(t *testing.T) {
	f := newLinkFixture(t)
	lockedUntil := linkNow.Add(time.Minute)
	u := f.storedUser(t, 0, &lockedUntil)
	f.expectPreTxLookups(t, u)
	f.expectTwoFactorLocks(u, f.credential(t, 0))

	_, err := f.executeWithCode(linkTestPassword, f.currentCode(t))

	if !errors.Is(err, sso.ErrLinkAccountLocked) {
		t.Fatalf("expected ErrLinkAccountLocked, got %v", err)
	}
	if f.tx.result != nil {
		t.Errorf("tx returned %v, want nil so the commit happens without changes", f.tx.result)
	}
}

func TestLinkIdentityCommand_Execute_TwoFactorEnabled_WrongCode_CountsFailure(t *testing.T) {
	tests := []struct {
		name     string
		lastUsed func(now time.Time) int64
		code     func(t *testing.T, f *linkFixture) string
	}{
		{
			name:     "wrong",
			lastUsed: func(time.Time) int64 { return 0 },
			code:     func(*testing.T, *linkFixture) string { return linkTestWrongCode },
		},
		{
			name:     "malformed",
			lastUsed: func(time.Time) int64 { return 0 },
			code:     func(*testing.T, *linkFixture) string { return "abcdef" },
		},
		{
			// Accepted codes are not accepted again (SPEC-016).
			name:     "reused",
			lastUsed: func(now time.Time) int64 { return totp.TimeStepAt(now) + 1 },
			code: func(t *testing.T, f *linkFixture) string {
				t.Helper()
				return f.currentCode(t)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLinkFixture(t)
			f.skipIfWrongCodeAccepted(t)
			u := f.storedUser(t, 1, nil)
			f.expectPreTxLookups(t, u)
			f.expectTwoFactorLocks(u, f.credential(t, tt.lastUsed(linkNow)))
			updated := f.captureUserUpdate()

			_, err := f.executeWithCode(linkTestPassword, tt.code(t, f))

			if !errors.Is(err, tfc.ErrTotpCodeMismatch) {
				t.Fatalf("expected ErrTotpCodeMismatch, got %v", err)
			}
			if f.tx.result != nil {
				t.Errorf("tx returned %v, want nil so the failure commits", f.tx.result)
			}
			if got := (*updated).FailedLoginCount(); got != 2 {
				t.Errorf("FailedLoginCount() = %d, want 2", got)
			}
		})
	}
}

func TestLinkIdentityCommand_Execute_TwoFactorEnabled_FifthWrongCode_LocksAndRequestsEmail(t *testing.T) {
	f := newLinkFixture(t)
	f.skipIfWrongCodeAccepted(t)
	u := f.storedUser(t, user.MaxFailedLoginAttempts-1, nil)
	f.expectPreTxLookups(t, u)
	f.expectTwoFactorLocks(u, f.credential(t, 0))
	updated := f.captureUserUpdate()
	var n emailnotification.EmailNotification
	f.notifs.EXPECT().Create(inSSOTxMatcher{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, got emailnotification.EmailNotification) error {
			n = got
			return nil
		})

	_, err := f.executeWithCode(linkTestPassword, linkTestWrongCode)

	if !errors.Is(err, tfc.ErrTotpCodeMismatch) {
		t.Fatalf("expected ErrTotpCodeMismatch, got %v", err)
	}
	if got := (*updated).LockedUntil(); got == nil || !got.Equal(linkNow.Add(user.LockDuration)) {
		t.Errorf("LockedUntil() = %v, want %v", got, linkNow.Add(user.LockDuration))
	}
	if n == nil || n.Kind() != emailnotification.EmailKindAccountLocked {
		t.Errorf("notification = %v, want an account_locked email", n)
	}
}

// One submission counts at most one failure (SPEC-016), so the code is not
// verified after a wrong password.
func TestLinkIdentityCommand_Execute_TwoFactorEnabled_WrongPasswordAndCode_CountsOnce(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 1, nil)
	f.expectPreTxLookups(t, u)
	f.expectTwoFactorLocks(u, f.credential(t, 0))
	updated := f.captureUserUpdate()

	_, err := f.executeWithCode("WrongPass1!", linkTestWrongCode)

	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("expected ErrPasswordMismatch, got %v", err)
	}
	if got := (*updated).FailedLoginCount(); got != 2 {
		t.Errorf("FailedLoginCount() = %d, want 2", got)
	}
}

func TestLinkIdentityCommand_Execute_TwoFactorEnabled_CorrectCode_LinksAndRecordsTimeStep(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 2, nil)
	f.expectPreTxLookups(t, u)
	f.expectTwoFactorLocks(u, f.credential(t, 0))
	f.idRepo.EXPECT().Create(inSSOTxMatcher{}, gomock.Any()).Return(nil)
	f.linkRepo.EXPECT().DeleteByTokenHash(inSSOTxMatcher{}, f.token.Hash()).Return(nil)
	updated := f.captureUserUpdate()
	var verified tfc.TwoFactorCredential
	f.creds.EXPECT().UpdateVerification(inSSOTxMatcher{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, c tfc.TwoFactorCredential) error {
			verified = c
			return nil
		})
	captureSessionCreateSSO(f.sessRepo, f.userID, linkNow)

	out, err := f.executeWithCode(linkTestPassword, f.currentCode(t))

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Auth == nil {
		t.Fatal("Auth = nil, want the session")
	}
	if verified == nil || verified.LastUsedTimeStep() != totp.TimeStepAt(linkNow) {
		t.Errorf("UpdateVerification credential = %v, want LastUsedTimeStep %d", verified, totp.TimeStepAt(linkNow))
	}
	if got := (*updated).FailedLoginCount(); got != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", got)
	}
}

func TestLinkIdentityCommand_Execute_TwoFactorEnabled_UpdateVerificationFails_RollsBack(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)
	f.expectPreTxLookups(t, u)
	f.expectTwoFactorLocks(u, f.credential(t, 0))
	f.idRepo.EXPECT().Create(inSSOTxMatcher{}, gomock.Any()).Return(nil).AnyTimes()
	f.linkRepo.EXPECT().DeleteByTokenHash(inSSOTxMatcher{}, f.token.Hash()).Return(nil).AnyTimes()
	f.sessRepo.EXPECT().Create(inSSOTxMatcher{}, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	f.creds.EXPECT().UpdateVerification(inSSOTxMatcher{}, gomock.Any()).Return(errLinkDBFail)

	out, err := f.executeWithCode(linkTestPassword, f.currentCode(t))

	if !errors.Is(err, errLinkDBFail) {
		t.Fatalf("expected the storage error, got %v", err)
	}
	if !errors.Is(f.tx.result, errLinkDBFail) {
		t.Errorf("tx returned %v, want the storage error so the transaction rolls back", f.tx.result)
	}
	if out.Auth != nil {
		t.Errorf("Auth = %+v, want nil", out.Auth)
	}
}

func TestLinkIdentityCommand_Execute_CredentialLockFails_RollsBack(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)
	f.expectPreTxLookups(t, u)
	f.expectUserAndRequestLocks(u)
	f.creds.EXPECT().FindByUserIDForUpdate(inSSOTxMatcher{}, f.userID).Return(nil, errLinkDBFail)

	_, err := f.executeWithCode(linkTestPassword, linkTestWrongCode)

	if !errors.Is(err, errLinkDBFail) {
		t.Fatalf("expected the storage error, got %v", err)
	}
}
