package twofactor_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/session"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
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

var (
	fixedNow = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	cipher   = twofactortest.Cipher{Current: 2}
)

const email = user.Email("alice@example.com")

var errDB = errors.New("db down")

type startFixture struct {
	users         *usermock.MockRepository
	sessions      *sessionmock.MockRepository
	credentials   *credentialmock.MockRepository
	registrations *registrationmock.MockRepository
	cmd           *twofactor.StartRegistrationCommand
	user          user.User
	sess          session.Session
}

// newStartFixture signs in a user with a password whose session was
// reauthenticated reauthAgo before fixedNow. Its strict mocks fail on any
// repository call the test does not expect.
func newStartFixture(t *testing.T, reauthAgo time.Duration) *startFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := &startFixture{
		users:         usermock.NewMockRepository(ctrl),
		sessions:      sessionmock.NewMockRepository(ctrl),
		credentials:   credentialmock.NewMockRepository(ctrl),
		registrations: registrationmock.NewMockRepository(ctrl),
	}
	password, err := user.NewPassword("Correct-horse-1")
	if err != nil {
		t.Fatalf("NewPassword: %v", err)
	}
	f.user = user.New(uuid.New(), email, "Alice", password)
	f.sess = sessiontest.New(t, uuid.New(), f.user.ID(), session.ExpiresAt(fixedNow)).
		MarkReauthenticated(fixedNow.Add(-reauthAgo))
	f.cmd = twofactor.NewStartRegistrationCommand(
		f.users, f.sessions, f.credentials, f.registrations, cipher,
		&testutil.MarkingTxManager{}, testutil.FixedClock{Time: fixedNow},
	)
	return f
}

func (f *startFixture) expectLocked(u user.User) {
	f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(u, nil)
	f.sessions.EXPECT().LockByID(testutil.InTx{}, f.sess.ID()).Return(true, nil)
}

func (f *startFixture) expectNotEnabled() {
	f.credentials.EXPECT().FindByUserID(testutil.InTx{}, f.user.ID()).
		Return(nil, twofactorcredential.ErrTwoFactorNotEnabled)
}

func (f *startFixture) execute() (twofactor.StartRegistrationOutput, error) {
	return f.cmd.Execute(context.Background(), twofactor.StartRegistrationInput{User: f.user, Session: f.sess})
}

func TestStartRegistrationCommand_Execute_savesRegistrationOfSessionAndReturnsItsSecret(t *testing.T) {
	f := newStartFixture(t, time.Minute)
	f.expectLocked(f.user)
	f.expectNotEnabled()
	var saved totpregistration.TotpRegistration
	f.registrations.EXPECT().Save(testutil.InTx{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, r totpregistration.TotpRegistration) error {
			saved = r
			return nil
		})

	out, err := f.execute()
	if err != nil {
		t.Fatalf("Execute error = %v", err)
	}

	if saved.UserID() != f.user.ID() || saved.SessionID() != f.sess.ID() {
		t.Errorf("saved user/session = %s/%s, want %s/%s", saved.UserID(), saved.SessionID(), f.user.ID(), f.sess.ID())
	}
	if want := fixedNow.Add(10 * time.Minute); !saved.ExpiresAt().Equal(want) {
		t.Errorf("saved ExpiresAt = %v, want %v", saved.ExpiresAt(), want)
	}
	stored, err := cipher.Decrypt(saved.UserID(), saved.EncryptedSecret(), saved.KeyVersion())
	if err != nil {
		t.Fatalf("decrypt saved secret: %v", err)
	}
	if stored.Base32() != out.Secret.Base32() {
		t.Error("returned secret differs from the saved one")
	}
	if want := totp.NewRegistrationURI(out.Secret, string(email)).Value(); out.RegistrationURI.Value() != want {
		t.Errorf("RegistrationURI = %q, want %q", out.RegistrationURI.Value(), want)
	}
}

func TestStartRegistrationCommand_Execute_usesEmailOfLockedUser(t *testing.T) {
	f := newStartFixture(t, time.Minute)
	f.expectLocked(f.user.ChangeEmail("new@example.com"))
	f.expectNotEnabled()
	f.registrations.EXPECT().Save(testutil.InTx{}, gomock.Any()).Return(nil)

	out, err := f.execute()
	if err != nil {
		t.Fatalf("Execute error = %v", err)
	}
	if !strings.Contains(out.RegistrationURI.Value(), ":new@example.com?") {
		t.Errorf("RegistrationURI = %q, want the locked user's email", out.RegistrationURI.Value())
	}
}

func TestStartRegistrationCommand_Execute_rejectsExpiredReauthenticationWithoutTouchingStorage(t *testing.T) {
	// Exactly the window after reauthentication is expired (SPEC-014).
	f := newStartFixture(t, session.ReauthenticationWindow)

	if _, err := f.execute(); !errors.Is(err, authuc.ErrReauthRequired) {
		t.Errorf("Execute error = %v, want ErrReauthRequired", err)
	}
}

func TestStartRegistrationCommand_Execute_rejectsUserWithoutPassword(t *testing.T) {
	f := newStartFixture(t, time.Minute)
	f.expectLocked(user.NewWithoutPassword(f.user.ID(), email, "Alice"))

	if _, err := f.execute(); !errors.Is(err, totpregistration.ErrPasswordRequired) {
		t.Errorf("Execute error = %v, want ErrPasswordRequired", err)
	}
}

func TestStartRegistrationCommand_Execute_rejectsUserWithTwoFactorEnabled(t *testing.T) {
	f := newStartFixture(t, time.Minute)
	f.expectLocked(f.user)
	enabled, _, err := twofactorcredential.Enable(twofactorcredential.EnableParams{
		UserID: f.user.ID(), EncryptedSecret: mustEncrypt(t, f.user.ID()), KeyVersion: cipher.Current, Now: fixedNow,
	}, twofactortest.Hasher{Current: 1})
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	f.credentials.EXPECT().FindByUserID(testutil.InTx{}, f.user.ID()).Return(enabled, nil)

	if _, err := f.execute(); !errors.Is(err, twofactorcredential.ErrTwoFactorAlreadyEnabled) {
		t.Errorf("Execute error = %v, want ErrTwoFactorAlreadyEnabled", err)
	}
}

func TestStartRegistrationCommand_Execute_rejectsSessionDeletedBeforeTheLock(t *testing.T) {
	f := newStartFixture(t, time.Minute)
	f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil)
	f.sessions.EXPECT().LockByID(testutil.InTx{}, f.sess.ID()).Return(false, nil)

	if _, err := f.execute(); !errors.Is(err, session.ErrSessionNotFound) {
		t.Errorf("Execute error = %v, want ErrSessionNotFound", err)
	}
}

func TestStartRegistrationCommand_Execute_returnsStorageErrors(t *testing.T) {
	cases := map[string]func(f *startFixture){
		"lock user": func(f *startFixture) {
			f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(nil, errDB)
		},
		"check session": func(f *startFixture) {
			f.users.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil)
			f.sessions.EXPECT().LockByID(testutil.InTx{}, f.sess.ID()).Return(false, errDB)
		},
		"find credential": func(f *startFixture) {
			f.expectLocked(f.user)
			f.credentials.EXPECT().FindByUserID(testutil.InTx{}, f.user.ID()).Return(nil, errDB)
		},
		"save registration": func(f *startFixture) {
			f.expectLocked(f.user)
			f.expectNotEnabled()
			f.registrations.EXPECT().Save(testutil.InTx{}, gomock.Any()).Return(errDB)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f := newStartFixture(t, time.Minute)
			setup(f)

			if _, err := f.execute(); !errors.Is(err, errDB) {
				t.Errorf("Execute error = %v, want %v", err, errDB)
			}
		})
	}
}

func mustEncrypt(t *testing.T, userID uuid.UUID) totp.EncryptedSecret {
	t.Helper()
	secret, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret: %v", err)
	}
	enc, _, err := cipher.Encrypt(userID, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	return enc
}
