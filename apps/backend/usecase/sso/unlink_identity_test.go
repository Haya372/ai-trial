package sso_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/session"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	useridentitymock "github.com/Haya372/ai-trial/backend/domain/useridentity/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
	ssomock "github.com/Haya372/ai-trial/backend/usecase/sso/generated"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

const unlinkTestProvider = "mock"

var (
	unlinkNow   = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	errUnlinkDB = errors.New("db down")
)

type unlinkFixture struct {
	userRepo *usermock.MockRepository
	sessRepo *sessionmock.MockRepository
	idRepo   *useridentitymock.MockRepository
	cmd      *sso.UnlinkIdentityCommand
	user     user.User
	sess     session.Session
}

// newUnlinkFixture signs in a user with a password whose session was
// reauthenticated a minute before unlinkNow. Its strict mocks fail on any
// repository call the test does not expect.
func newUnlinkFixture(t *testing.T) *unlinkFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	ur := usermock.NewMockRepository(ctrl)
	sr := sessionmock.NewMockRepository(ctrl)
	ir := useridentitymock.NewMockRepository(ctrl)
	registry := sso.NewIdentityProviderRegistry(map[string]sso.IdentityProvider{
		unlinkTestProvider: ssomock.NewMockIdentityProvider(ctrl),
	})
	u := newUnlinkUserWithPassword(t, uuid.New())
	sess := sessiontest.New(t, uuid.New(), u.ID(), session.ExpiresAt(unlinkNow)).
		MarkReauthenticated(unlinkNow.Add(-time.Minute))
	return &unlinkFixture{
		userRepo: ur,
		sessRepo: sr,
		idRepo:   ir,
		cmd: sso.NewUnlinkIdentityCommand(
			registry, ur, sr, ir, &testutil.MarkingTxManager{}, testutil.FixedClock{Time: unlinkNow},
		),
		user: u,
		sess: sess,
	}
}

func newUnlinkUserWithPassword(t *testing.T, id uuid.UUID) user.User {
	t.Helper()
	p, err := user.NewPassword(linkTestPassword)
	if err != nil {
		t.Fatalf("NewPassword: %v", err)
	}
	u, err := user.Restore(user.RestoreParams{
		ID: id, Email: user.Email(linkTestEmail), DisplayName: cbAliceName, PasswordHash: p.Hash(),
	})
	if err != nil {
		t.Fatalf("Restore user: %v", err)
	}
	return u
}

func (f *unlinkFixture) execute(provider string) error {
	return f.cmd.Execute(context.Background(), sso.UnlinkIdentityInput{
		User: f.user, Session: f.sess, Provider: provider,
	})
}

func TestUnlinkIdentityCommand_Execute_WithPassword_DeletesIdentityInTx(t *testing.T) {
	f := newUnlinkFixture(t)
	gomock.InOrder(
		f.userRepo.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil),
		f.sessRepo.EXPECT().ExistsByID(testutil.InTx{}, f.sess.ID()).Return(true, nil),
		f.idRepo.EXPECT().DeleteByUserIDAndProvider(testutil.InTx{}, f.user.ID(), unlinkTestProvider).Return(nil),
	)

	if err := f.execute(unlinkTestProvider); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// The reauthentication is checked before the provider, in the order SPEC-014
// fixes for this endpoint.
func TestUnlinkIdentityCommand_Execute_NotReauthenticated_ReturnsReauthRequired(t *testing.T) {
	tests := []struct {
		name     string
		sess     func(f *unlinkFixture) session.Session
		provider string
	}{
		{"never reauthenticated", func(f *unlinkFixture) session.Session {
			return sessiontest.New(t, f.sess.ID(), f.user.ID(), session.ExpiresAt(unlinkNow))
		}, unlinkTestProvider},
		{"expired exactly now", func(f *unlinkFixture) session.Session {
			return f.sess.MarkReauthenticated(unlinkNow.Add(-session.ReauthenticationWindow))
		}, unlinkTestProvider},
		{"expired with unknown provider", func(f *unlinkFixture) session.Session {
			return f.sess.MarkReauthenticated(unlinkNow.Add(-session.ReauthenticationWindow))
		}, "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newUnlinkFixture(t)
			f.sess = tt.sess(f)

			err := f.execute(tt.provider)

			if !errors.Is(err, authuc.ErrReauthRequired) {
				t.Errorf("err = %v, want ErrReauthRequired", err)
			}
		})
	}
}

func TestUnlinkIdentityCommand_Execute_UnknownProvider_ReturnsUnknownIdentityProvider(t *testing.T) {
	f := newUnlinkFixture(t)

	err := f.execute("unknown")

	if !errors.Is(err, sso.ErrUnknownIdentityProvider) {
		t.Errorf("err = %v, want ErrUnknownIdentityProvider", err)
	}
}

// The user read again under the row lock decides, not the one in the input.
func TestUnlinkIdentityCommand_Execute_LockedUserWithoutPassword_ReturnsPasswordRequired(t *testing.T) {
	f := newUnlinkFixture(t)
	locked := user.NewWithoutPassword(f.user.ID(), user.Email(linkTestEmail), cbAliceName)
	f.userRepo.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(locked, nil)
	f.sessRepo.EXPECT().ExistsByID(testutil.InTx{}, f.sess.ID()).Return(true, nil)

	err := f.execute(unlinkTestProvider)

	if !errors.Is(err, useridentity.ErrPasswordRequiredForUnlink) {
		t.Errorf("err = %v, want ErrPasswordRequired", err)
	}
}

// A password change or setup on another device deletes this session under
// the same row lock while the request waits for it, so the request is
// answered as signed out rather than unlinking (SPEC-014).
func TestUnlinkIdentityCommand_Execute_SessionDeletedWhileWaiting_ReturnsSessionNotFound(t *testing.T) {
	f := newUnlinkFixture(t)
	f.userRepo.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil)
	f.sessRepo.EXPECT().ExistsByID(testutil.InTx{}, f.sess.ID()).Return(false, nil)

	err := f.execute(unlinkTestProvider)

	if !errors.Is(err, session.ErrSessionNotFound) {
		t.Errorf("err = %v, want ErrSessionNotFound", err)
	}
}

func TestUnlinkIdentityCommand_Execute_RepositoryErrors_AreReturned(t *testing.T) {
	tests := []struct {
		name   string
		expect func(f *unlinkFixture)
		want   error
	}{
		{"user deleted", func(f *unlinkFixture) {
			f.userRepo.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(nil, user.ErrUserNotFound)
		}, user.ErrUserNotFound},
		{"lock fails", func(f *unlinkFixture) {
			f.userRepo.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(nil, errUnlinkDB)
		}, errUnlinkDB},
		{"session check fails", func(f *unlinkFixture) {
			f.userRepo.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil)
			f.sessRepo.EXPECT().ExistsByID(testutil.InTx{}, f.sess.ID()).Return(false, errUnlinkDB)
		}, errUnlinkDB},
		{"delete fails", func(f *unlinkFixture) {
			f.userRepo.EXPECT().FindByIDForUpdate(testutil.InTx{}, f.user.ID()).Return(f.user, nil)
			f.sessRepo.EXPECT().ExistsByID(testutil.InTx{}, f.sess.ID()).Return(true, nil)
			f.idRepo.EXPECT().DeleteByUserIDAndProvider(testutil.InTx{}, f.user.ID(), unlinkTestProvider).
				Return(errUnlinkDB)
		}, errUnlinkDB},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newUnlinkFixture(t)
			tt.expect(f)

			err := f.execute(unlinkTestProvider)

			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}
