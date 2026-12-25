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
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	tokenmock "github.com/Haya372/ai-trial/backend/domain/passwordresettoken/generated"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	challengemock "github.com/Haya372/ai-trial/backend/domain/twofactorchallenge/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

const (
	resetPlainToken = "plain-reset-token"
	newPassword     = "NewSecure2@"
)

type resetFixture struct {
	users      *usermock.MockRepository
	tokens     *tokenmock.MockRepository
	sessions   *sessionmock.MockRepository
	changes    *changemock.MockRepository
	challenges *challengemock.MockRepository
	tx         *recordingTx
	cmd        *authuc.ResetPasswordCommand
	login      *loginFixture
	hash       passwordresettoken.TokenHash
}

func newResetFixture(t *testing.T) *resetFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := &resetFixture{
		users:      usermock.NewMockRepository(ctrl),
		tokens:     tokenmock.NewMockRepository(ctrl),
		sessions:   sessionmock.NewMockRepository(ctrl),
		changes:    changemock.NewMockRepository(ctrl),
		challenges: challengemock.NewMockRepository(ctrl),
		tx:         &recordingTx{},
		// loginFixture is reused only to build stored users.
		login: newLoginFixture(t),
		hash:  passwordresettoken.NewToken(resetPlainToken).Hash(),
	}
	f.cmd = authuc.NewResetPasswordCommand(
		f.users, f.tokens, f.sessions, f.changes, f.challenges, f.tx, testutil.FixedClock{Time: fixedNow},
	)
	return f
}

func (f *resetFixture) reset(token, password string) error {
	return f.cmd.Execute(context.Background(), authuc.ResetPasswordInput{Token: token, Password: password})
}

// storedToken returns a token for userID issued issuedAgoMinutes before fixedNow.
func (f *resetFixture) storedToken(
	t *testing.T, userID uuid.UUID, issuedAgoMinutes int,
) passwordresettoken.PasswordResetToken {
	t.Helper()
	created := fixedNow.Add(-time.Duration(issuedAgoMinutes) * time.Minute)
	tok, err := passwordresettoken.Restore(passwordresettoken.RestoreParams{
		ID: uuid.New(), UserID: userID, TokenHash: f.hash,
		CreatedAt: created, ExpiresAt: created.Add(passwordresettoken.ExpiryDuration),
	})
	if err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	return tok
}

func TestResetPasswordCommand_Execute_ValidToken_ResetsPasswordAndRevokesSessions(t *testing.T) {
	f := newResetFixture(t)
	lockedUntil := fixedNow.Add(10 * time.Minute)
	u := f.login.user(t, uuid.New(), userState{failedCount: 3, lockedUntil: &lockedUntil})
	tok := f.storedToken(t, u.ID(), 10)

	var saved user.User
	f.tokens.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(tok, nil)
	// users is locked before password_reset_tokens to match the request flow's
	// lock order (SPEC-011).
	gomock.InOrder(
		f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil),
		f.tokens.EXPECT().FindByTokenHashForUpdate(inTxMatcher{}, f.hash).Return(tok, nil),
		f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).DoAndReturn(func(_ context.Context, nu user.User) error {
			saved = nu
			return nil
		}),
		f.sessions.EXPECT().DeleteByUserID(inTxMatcher{}, u.ID()).Return(nil),
		f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, u.ID()).Return(nil),
		f.challenges.EXPECT().DeleteByUserID(inTxMatcher{}, u.ID()).Return(nil),
		f.tokens.EXPECT().Delete(inTxMatcher{}, tok.ID()).Return(nil),
	)

	if err := f.reset(resetPlainToken, newPassword); err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
	if f.tx.calls != 1 {
		t.Errorf("RunInTx calls = %d, want 1", f.tx.calls)
	}
	lp, err := user.NewLoginPassword(newPassword)
	if err != nil {
		t.Fatalf("NewLoginPassword() unexpected error: %v", err)
	}
	if err := saved.ComparePassword(lp); err != nil {
		t.Errorf("saved password hash does not match the new password: %v", err)
	}
	if saved.FailedLoginCount() != 0 {
		t.Errorf("FailedLoginCount = %d, want 0", saved.FailedLoginCount())
	}
	if saved.LockedUntil() != nil {
		t.Errorf("LockedUntil = %v, want nil", saved.LockedUntil())
	}
}

func TestResetPasswordCommand_Execute_SamePassword_IsAccepted(t *testing.T) {
	f := newResetFixture(t)
	u := f.login.user(t, uuid.New(), userState{password: testPassword})
	tok := f.storedToken(t, u.ID(), 1)
	f.tokens.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(tok, nil)
	f.users.EXPECT().FindByIDForUpdate(gomock.Any(), u.ID()).Return(u, nil)
	f.tokens.EXPECT().FindByTokenHashForUpdate(gomock.Any(), f.hash).Return(tok, nil)
	f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)
	f.sessions.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(nil)
	f.changes.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(nil)
	f.challenges.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(nil)
	f.tokens.EXPECT().Delete(gomock.Any(), tok.ID()).Return(nil)

	if err := f.reset(resetPlainToken, testPassword); err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
}

func TestResetPasswordCommand_Execute_InvalidPassword_ReturnsValidationErrorWithoutTouchingToken(t *testing.T) {
	cases := []struct {
		name  string
		token string
	}{
		{"with token", resetPlainToken},
		// The password is checked first, so its detail is reported even when
		// the token is missing too.
		{"empty token", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newResetFixture(t)

			err := f.reset(tc.token, "short")

			ve, ok := errors.AsType[*domain.ValidationError](err)
			if !ok {
				t.Fatalf("Execute() error = %v, want *domain.ValidationError", err)
			}
			if len(ve.Details) != 1 || ve.Details[0].Field != "password" ||
				ve.Details[0].Code != user.CodePasswordTooShort {
				t.Errorf("Details = %+v, want one password TOO_SHORT detail", ve.Details)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx calls = %d, want 0", f.tx.calls)
			}
		})
	}
}

func TestResetPasswordCommand_Execute_EmptyToken_ReturnsValidationErrorWithoutDetails(t *testing.T) {
	f := newResetFixture(t)

	err := f.reset("", newPassword)

	ve, ok := errors.AsType[*domain.ValidationError](err)
	if !ok {
		t.Fatalf("Execute() error = %v, want *domain.ValidationError", err)
	}
	if len(ve.Details) != 0 {
		t.Errorf("Details = %+v, want none", ve.Details)
	}
}

func TestResetPasswordCommand_Execute_TokenRejectedBeforeTransaction(t *testing.T) {
	cases := []struct {
		name    string
		find    func(f *resetFixture) (passwordresettoken.PasswordResetToken, error)
		wantErr error
	}{
		{
			name: "unknown token",
			find: func(*resetFixture) (passwordresettoken.PasswordResetToken, error) {
				return nil, passwordresettoken.ErrPasswordResetTokenNotFound
			},
			wantErr: passwordresettoken.ErrPasswordResetTokenNotFound,
		},
		{
			name: "expired exactly at 30 minutes",
			find: func(f *resetFixture) (passwordresettoken.PasswordResetToken, error) {
				return f.storedToken(t, uuid.New(), 30), nil
			},
			wantErr: passwordresettoken.ErrPasswordResetTokenExpired,
		},
		{
			name: "lookup failure",
			find: func(*resetFixture) (passwordresettoken.PasswordResetToken, error) {
				return nil, errDBFailure
			},
			wantErr: errDBFailure,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newResetFixture(t)
			f.tokens.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(tc.find(f))

			err := f.reset(resetPlainToken, newPassword)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("Execute() error = %v, want %v", err, tc.wantErr)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx calls = %d, want 0", f.tx.calls)
			}
		})
	}
}

func TestResetPasswordCommand_Execute_RejectedInsideTransaction_DoesNotUpdate(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(f *resetFixture, u user.User, tok passwordresettoken.PasswordResetToken)
		wantErr error
	}{
		{
			name: "user deleted after lookup",
			setup: func(f *resetFixture, u user.User, _ passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(nil, user.ErrUserNotFound)
			},
			wantErr: passwordresettoken.ErrPasswordResetTokenNotFound,
		},
		{
			name: "token used by a concurrent reset",
			setup: func(f *resetFixture, u user.User, _ passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
				f.tokens.EXPECT().FindByTokenHashForUpdate(inTxMatcher{}, f.hash).
					Return(nil, passwordresettoken.ErrPasswordResetTokenNotFound)
			},
			wantErr: passwordresettoken.ErrPasswordResetTokenNotFound,
		},
		{
			name: "token expired while waiting for the lock",
			setup: func(f *resetFixture, u user.User, _ passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
				f.tokens.EXPECT().FindByTokenHashForUpdate(inTxMatcher{}, f.hash).
					Return(f.storedToken(t, u.ID(), 31), nil)
			},
			wantErr: passwordresettoken.ErrPasswordResetTokenExpired,
		},
		{
			name: "user lock failure",
			setup: func(f *resetFixture, u user.User, _ passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(nil, errDBFailure)
			},
			wantErr: errDBFailure,
		},
		{
			name: "token lock failure",
			setup: func(f *resetFixture, u user.User, _ passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
				f.tokens.EXPECT().FindByTokenHashForUpdate(inTxMatcher{}, f.hash).Return(nil, errDBFailure)
			},
			wantErr: errDBFailure,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newResetFixture(t)
			u := f.login.user(t, uuid.New(), userState{})
			tok := f.storedToken(t, u.ID(), 1)
			f.tokens.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(tok, nil)
			tc.setup(f, u, tok)

			err := f.reset(resetPlainToken, newPassword)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("Execute() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestResetPasswordCommand_Execute_WriteFailure_ReturnsError(t *testing.T) {
	cases := []struct {
		name  string
		setup func(f *resetFixture, u user.User, tok passwordresettoken.PasswordResetToken)
	}{
		{
			name: "update user",
			setup: func(f *resetFixture, _ user.User, _ passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(errDBFailure)
			},
		},
		{
			name: "delete sessions",
			setup: func(f *resetFixture, u user.User, _ passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)
				f.sessions.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(errDBFailure)
			},
		},
		{
			name: "delete email change request",
			setup: func(f *resetFixture, u user.User, _ passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)
				f.sessions.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(nil)
				f.changes.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(errDBFailure)
			},
		},
		{
			name: "delete two-factor challenges",
			setup: func(f *resetFixture, u user.User, _ passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)
				f.sessions.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(nil)
				f.changes.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(nil)
				f.challenges.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(errDBFailure)
			},
		},
		{
			name: "delete token",
			setup: func(f *resetFixture, u user.User, tok passwordresettoken.PasswordResetToken) {
				f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)
				f.sessions.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(nil)
				f.changes.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(nil)
				f.challenges.EXPECT().DeleteByUserID(gomock.Any(), u.ID()).Return(nil)
				f.tokens.EXPECT().Delete(gomock.Any(), tok.ID()).Return(errDBFailure)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newResetFixture(t)
			u := f.login.user(t, uuid.New(), userState{})
			tok := f.storedToken(t, u.ID(), 1)
			f.tokens.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(tok, nil)
			f.users.EXPECT().FindByIDForUpdate(gomock.Any(), u.ID()).Return(u, nil)
			f.tokens.EXPECT().FindByTokenHashForUpdate(gomock.Any(), f.hash).Return(tok, nil)
			tc.setup(f, u, tok)

			if err := f.reset(resetPlainToken, newPassword); !errors.Is(err, errDBFailure) {
				t.Errorf("Execute() error = %v, want %v", err, errDBFailure)
			}
		})
	}
}
