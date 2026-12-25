package twofactor_test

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
	notificationmock "github.com/Haya372/ai-trial/backend/domain/emailnotification/generated"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	registrationmock "github.com/Haya372/ai-trial/backend/domain/totpregistration/generated"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	credentialmock "github.com/Haya372/ai-trial/backend/domain/twofactorcredential/generated"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
	"github.com/Haya372/ai-trial/backend/usecase/twofactor"
)

const enableTestOrigin = "https://app.example.com"

var hasher = twofactortest.Hasher{Current: 3}

// movableClock lets a test move time while the command waits on a lock.
type movableClock struct{ now time.Time }

func (c *movableClock) Now() time.Time { return c.now }

type enableFixture struct {
	users         *usermock.MockRepository
	credentials   *credentialmock.MockRepository
	registrations *registrationmock.MockRepository
	notifications *notificationmock.MockRepository
	cmd           *twofactor.EnableCommand
	clock         *movableClock
	user          user.User
	sess          session.Session
	secret        totp.Secret
}

// newEnableFixture signs in a user with a password. Its strict mocks fail on
// any repository call the test does not expect.
func newEnableFixture(t *testing.T) *enableFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := &enableFixture{
		users:         usermock.NewMockRepository(ctrl),
		credentials:   credentialmock.NewMockRepository(ctrl),
		registrations: registrationmock.NewMockRepository(ctrl),
		notifications: notificationmock.NewMockRepository(ctrl),
		clock:         &movableClock{now: fixedNow},
	}
	password, err := user.NewPassword("Correct-horse-1")
	if err != nil {
		t.Fatalf("NewPassword: %v", err)
	}
	f.user = user.New(uuid.New(), email, "Alice", password)
	f.sess = sessiontest.New(t, uuid.New(), f.user.ID(), session.ExpiresAt(fixedNow))
	f.secret, err = totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret: %v", err)
	}
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry: %v", err)
	}
	origin, err := authuc.NewWebAppOrigin(enableTestOrigin)
	if err != nil {
		t.Fatalf("NewWebAppOrigin: %v", err)
	}
	f.cmd = twofactor.NewEnableCommand(
		f.users, f.credentials, f.registrations, f.notifications,
		cipher, hasher, registry, origin,
		&testutil.MarkingTxManager{}, f.clock,
	)
	return f
}

// registration encrypts f.secret with key version 1, older than
// cipher.Current, so confirming it re-encrypts the secret.
func (f *enableFixture) registration(
	t *testing.T, sessionID uuid.UUID, createdAgo time.Duration,
) totpregistration.TotpRegistration {
	t.Helper()
	enc, _, err := twofactortest.Cipher{Current: 1}.Encrypt(f.user.ID(), f.secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	created := fixedNow.Add(-createdAgo)
	r, err := totpregistration.Restore(totpregistration.RestoreParams{
		UserID: f.user.ID(), EncryptedSecret: enc, KeyVersion: 1, SessionID: sessionID,
		ExpiresAt: created.Add(totpregistration.ExpiryDuration), CreatedAt: created,
	})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	return r
}

func (f *enableFixture) codeAt(t *testing.T, at time.Time) string {
	t.Helper()
	code, err := pqtotp.GenerateCodeCustom(f.secret.Base32(), at, pqtotp.ValidateOpts{
		Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom: %v", err)
	}
	return code
}

func (f *enableFixture) expectPending(reg totpregistration.TotpRegistration) {
	f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil)
	f.credentials.EXPECT().FindByUserID(testutil.InTx{}, f.user.ID()).
		Return(nil, twofactorcredential.ErrTwoFactorNotEnabled)
	f.registrations.EXPECT().FindByUserIDForUpdate(testutil.InTx{}, f.user.ID()).Return(reg, nil)
}

func (f *enableFixture) execute(code string) (twofactor.EnableOutput, error) {
	return f.cmd.Execute(context.Background(), twofactor.EnableInput{User: f.user, Session: f.sess, Code: code})
}

func TestEnableCommand_Execute_createsCredentialRequestsEmailAndDeletesRegistration(t *testing.T) {
	f := newEnableFixture(t)
	f.expectPending(f.registration(t, f.sess.ID(), time.Minute))
	var created twofactorcredential.TwoFactorCredential
	var notification emailnotification.EmailNotification
	gomock.InOrder(
		f.credentials.EXPECT().Create(testutil.InTx{}, gomock.Any()).
			DoAndReturn(func(_ context.Context, c twofactorcredential.TwoFactorCredential) error {
				created = c
				return nil
			}),
		f.notifications.EXPECT().Create(testutil.InTx{}, gomock.Any()).
			DoAndReturn(func(_ context.Context, n emailnotification.EmailNotification) error {
				notification = n
				return nil
			}),
		f.registrations.EXPECT().DeleteByUserID(testutil.InTx{}, f.user.ID()).Return(nil),
	)

	// The previous step's code, padded with spaces, shows both that the
	// input is trimmed and that the matched step, not the current one, is
	// carried over.
	previous := fixedNow.Add(-totp.PeriodSeconds * time.Second)
	out, err := f.execute(" " + f.codeAt(t, previous) + " ")
	if err != nil {
		t.Fatalf("Execute error = %v", err)
	}

	if created.UserID() != f.user.ID() {
		t.Errorf("created UserID = %s, want %s", created.UserID(), f.user.ID())
	}
	if want := totp.TimeStepAt(previous); created.LastUsedTimeStep() != want {
		t.Errorf("created LastUsedTimeStep = %d, want %d", created.LastUsedTimeStep(), want)
	}
	if !created.EnabledAt().Equal(fixedNow) {
		t.Errorf("created EnabledAt = %v, want %v", created.EnabledAt(), fixedNow)
	}
	if created.KeyVersion() != cipher.Current {
		t.Errorf("created KeyVersion = %d, want the newest %d", created.KeyVersion(), cipher.Current)
	}
	if len(out.RecoveryCodes) != twofactorcredential.RecoveryCodeCount {
		t.Fatalf("len(RecoveryCodes) = %d, want %d", len(out.RecoveryCodes), twofactorcredential.RecoveryCodeCount)
	}
	if len(created.RecoveryCodes()) != twofactorcredential.RecoveryCodeCount {
		t.Errorf("len(created RecoveryCodes) = %d, want %d",
			len(created.RecoveryCodes()), twofactorcredential.RecoveryCodeCount)
	}
	if _, err := created.ConsumeRecoveryCode(hasher, out.RecoveryCodes[0].Display()); err != nil {
		t.Errorf("returned recovery code is not one of the created ones: %v", err)
	}

	if notification.Kind() != emailnotification.EmailKindTwoFactorEnabled {
		t.Errorf("notification Kind = %q, want %q", notification.Kind(), emailnotification.EmailKindTwoFactorEnabled)
	}
	params := notification.TemplateParams().Values()
	if got, want := params[emailnotification.ParamActivatedAt], "2026-12-25 19:00 JST"; got != want {
		t.Errorf("activatedAt = %q, want %q", got, want)
	}
	wantURL := enableTestOrigin + "/password-reset/request"
	if got := params[emailnotification.ParamResetRequestURL]; got != wantURL {
		t.Errorf("resetRequestUrl = %q, want %q", got, wantURL)
	}
}

func TestEnableCommand_Execute_rejectsEmptyCodeWithoutTouchingStorage(t *testing.T) {
	f := newEnableFixture(t)

	_, err := f.execute("  ")

	ve, ok := errors.AsType[*domain.ValidationError](err)
	if !ok {
		t.Fatalf("Execute error = %v, want a ValidationError", err)
	}
	if len(ve.Details) != 0 {
		t.Errorf("Details = %v, want none", ve.Details)
	}
}

func TestEnableCommand_Execute_rejectsCodeNotSixDigitsWithoutTouchingStorage(t *testing.T) {
	for _, code := range []string{"12345", "1234567", "12345a", "１２３４５６"} {
		t.Run(code, func(t *testing.T) {
			f := newEnableFixture(t)

			_, err := f.execute(code)

			ve, ok := errors.AsType[*domain.ValidationError](err)
			if !ok {
				t.Fatalf("Execute error = %v, want a ValidationError", err)
			}
			if len(ve.Details) != 1 || ve.Details[0].Field != "code" || ve.Details[0].Code != "INVALID_FORMAT" {
				t.Errorf("Details = %+v, want one INVALID_FORMAT on code", ve.Details)
			}
		})
	}
}

func TestEnableCommand_Execute_rejectsAlreadyEnabledBeforeReadingRegistration(t *testing.T) {
	f := newEnableFixture(t)
	f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil)
	f.credentials.EXPECT().FindByUserID(testutil.InTx{}, f.user.ID()).Return(nil, nil)

	_, err := f.execute("123456")

	if !errors.Is(err, twofactorcredential.ErrTwoFactorAlreadyEnabled) {
		t.Errorf("Execute error = %v, want ErrTwoFactorAlreadyEnabled", err)
	}
}

func TestEnableCommand_Execute_rejectsMissingRegistration(t *testing.T) {
	f := newEnableFixture(t)
	f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil)
	f.credentials.EXPECT().FindByUserID(testutil.InTx{}, f.user.ID()).
		Return(nil, twofactorcredential.ErrTwoFactorNotEnabled)
	f.registrations.EXPECT().FindByUserIDForUpdate(testutil.InTx{}, f.user.ID()).
		Return(nil, totpregistration.ErrTotpRegistrationNotFound)

	_, err := f.execute("123456")

	if !errors.Is(err, totpregistration.ErrTotpRegistrationNotFound) {
		t.Errorf("Execute error = %v, want ErrTotpRegistrationNotFound", err)
	}
}

func TestEnableCommand_Execute_rejectsRegistrationStartedByAnotherSession(t *testing.T) {
	f := newEnableFixture(t)
	f.expectPending(f.registration(t, uuid.New(), time.Minute))

	_, err := f.execute(f.codeAt(t, fixedNow))

	if !errors.Is(err, totpregistration.ErrTotpRegistrationSessionMismatch) {
		t.Errorf("Execute error = %v, want ErrTotpRegistrationSessionMismatch", err)
	}
}

func TestEnableCommand_Execute_rejectsRegistrationExactlyAtExpiry(t *testing.T) {
	f := newEnableFixture(t)
	f.expectPending(f.registration(t, f.sess.ID(), totpregistration.ExpiryDuration))

	_, err := f.execute(f.codeAt(t, fixedNow))

	if !errors.Is(err, totpregistration.ErrTotpRegistrationExpired) {
		t.Errorf("Execute error = %v, want ErrTotpRegistrationExpired", err)
	}
}

func TestEnableCommand_Execute_judgesExpiryAtTimeTheUserRowIsLocked(t *testing.T) {
	f := newEnableFixture(t)
	// Expires a second after the request arrives, but the lock is held by
	// another transaction for five.
	reg := f.registration(t, f.sess.ID(), totpregistration.ExpiryDuration-time.Second)
	code := f.codeAt(t, fixedNow)
	f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).
		DoAndReturn(func(context.Context, uuid.UUID) (user.User, error) {
			f.clock.now = fixedNow.Add(5 * time.Second)
			return f.user, nil
		})
	f.credentials.EXPECT().FindByUserID(testutil.InTx{}, f.user.ID()).
		Return(nil, twofactorcredential.ErrTwoFactorNotEnabled)
	f.registrations.EXPECT().FindByUserIDForUpdate(testutil.InTx{}, f.user.ID()).Return(reg, nil)

	_, err := f.execute(code)

	if !errors.Is(err, totpregistration.ErrTotpRegistrationExpired) {
		t.Errorf("Execute error = %v, want ErrTotpRegistrationExpired", err)
	}
}

func TestEnableCommand_Execute_rejectsWrongCodeKeepingRegistration(t *testing.T) {
	f := newEnableFixture(t)
	f.expectPending(f.registration(t, f.sess.ID(), time.Minute))

	// Two steps back is outside the accepted window (SPEC-016).
	_, err := f.execute(f.codeAt(t, fixedNow.Add(-2*totp.PeriodSeconds*time.Second)))

	if !errors.Is(err, twofactorcredential.ErrTotpCodeMismatch) {
		t.Errorf("Execute error = %v, want ErrTotpCodeMismatch", err)
	}
}

func TestEnableCommand_Execute_returnsUserNotFoundOfWithdrawnUser(t *testing.T) {
	f := newEnableFixture(t)
	f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(nil, user.ErrUserNotFound)

	_, err := f.execute("123456")

	if !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("Execute error = %v, want ErrUserNotFound", err)
	}
}

func TestEnableCommand_Execute_returnsStorageFailures(t *testing.T) {
	tests := []struct {
		name   string
		expect func(f *enableFixture)
	}{
		{"credential lookup", func(f *enableFixture) {
			f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil)
			f.credentials.EXPECT().FindByUserID(testutil.InTx{}, f.user.ID()).Return(nil, errDB)
		}},
		{"credential create", func(f *enableFixture) {
			f.credentials.EXPECT().Create(testutil.InTx{}, gomock.Any()).Return(errDB)
		}},
		{"email request", func(f *enableFixture) {
			f.credentials.EXPECT().Create(testutil.InTx{}, gomock.Any()).Return(nil)
			f.notifications.EXPECT().Create(testutil.InTx{}, gomock.Any()).Return(errDB)
		}},
		{"registration delete", func(f *enableFixture) {
			f.credentials.EXPECT().Create(testutil.InTx{}, gomock.Any()).Return(nil)
			f.notifications.EXPECT().Create(testutil.InTx{}, gomock.Any()).Return(nil)
			f.registrations.EXPECT().DeleteByUserID(testutil.InTx{}, f.user.ID()).Return(errDB)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newEnableFixture(t)
			if tt.name != "credential lookup" {
				f.expectPending(f.registration(t, f.sess.ID(), time.Minute))
			}
			tt.expect(f)

			_, err := f.execute(f.codeAt(t, fixedNow))

			if !errors.Is(err, errDB) {
				t.Errorf("Execute error = %v, want %v", err, errDB)
			}
		})
	}
}
