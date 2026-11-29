package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	notificationmock "github.com/Haya372/ai-trial/backend/domain/emailnotification/generated"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	tokenmock "github.com/Haya372/ai-trial/backend/domain/passwordresettoken/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

const wantResetURLPrefix = loginTestOrigin + "/password-reset#token="

type resetRequestFixture struct {
	users  *usermock.MockRepository
	tokens *tokenmock.MockRepository
	notifs *notificationmock.MockRepository
	tx     *recordingTx
	cmd    *authuc.RequestPasswordResetCommand
	login  *loginFixture
}

func newResetRequestFixture(t *testing.T) *resetRequestFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry() unexpected error: %v", err)
	}
	origin, err := authuc.NewWebAppOrigin(loginTestOrigin)
	if err != nil {
		t.Fatalf("NewWebAppOrigin() unexpected error: %v", err)
	}
	f := &resetRequestFixture{
		users:  usermock.NewMockRepository(ctrl),
		tokens: tokenmock.NewMockRepository(ctrl),
		notifs: notificationmock.NewMockRepository(ctrl),
		tx:     &recordingTx{},
		// loginFixture is reused only to build stored users.
		login: newLoginFixture(t),
	}
	f.cmd = authuc.NewRequestPasswordResetCommand(
		f.users, f.tokens, f.notifs, f.tx, testutil.FixedClock{Time: fixedNow}, registry, origin,
	)
	return f
}

func (f *resetRequestFixture) request(email string) error {
	return f.cmd.Execute(context.Background(), authuc.RequestPasswordResetInput{Email: email})
}

func TestRequestPasswordResetCommand_Execute_KnownEmail_IssuesTokenAndRequestsEmail(t *testing.T) {
	f := newResetRequestFixture(t)
	u := f.login.user(t, uuid.New(), userState{})
	f.users.EXPECT().FindByEmail(gomock.Any(), f.login.email).Return(u, nil)

	// The users row must be locked before the old token is deleted, and the
	// old token deleted before the new one is stored (SPEC-011).
	var stored passwordresettoken.PasswordResetToken
	var sent emailnotification.EmailNotification
	gomock.InOrder(
		f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil),
		f.tokens.EXPECT().DeleteByUserID(inTxMatcher{}, u.ID()).Return(nil),
		f.tokens.EXPECT().Create(inTxMatcher{}, gomock.Any()).
			DoAndReturn(func(_ context.Context, tok passwordresettoken.PasswordResetToken) error {
				stored = tok
				return nil
			}),
		f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).
			DoAndReturn(func(_ context.Context, n emailnotification.EmailNotification) error {
				sent = n
				return nil
			}),
	)

	if err := f.request(loginTestEmail); err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
	if f.tx.calls != 1 {
		t.Errorf("RunInTx called %d times, want 1", f.tx.calls)
	}
	if stored.UserID() != u.ID() {
		t.Errorf("token UserID() = %v, want %v", stored.UserID(), u.ID())
	}
	if want := fixedNow.Add(passwordresettoken.ExpiryDuration); !stored.ExpiresAt().Equal(want) {
		t.Errorf("token ExpiresAt() = %v, want %v", stored.ExpiresAt(), want)
	}

	if sent.Kind() != emailnotification.EmailKindPasswordReset {
		t.Errorf("Kind() = %q, want %q", sent.Kind(), emailnotification.EmailKindPasswordReset)
	}
	if sent.UserID() != u.ID() {
		t.Errorf("UserID() = %v, want %v", sent.UserID(), u.ID())
	}
	if sent.Recipient().String() != loginTestEmail {
		t.Errorf("Recipient() = %q, want %q", sent.Recipient(), loginTestEmail)
	}
	if !sent.RequestedAt().Equal(fixedNow) {
		t.Errorf("RequestedAt() = %v, want %v", sent.RequestedAt(), fixedNow)
	}
	params := sent.TemplateParams().Values()
	resetURL, ok := params[emailnotification.ParamResetURL]
	if len(params) != 1 || !ok || !strings.HasPrefix(resetURL, wantResetURLPrefix) {
		t.Fatalf("TemplateParams() = %v, want only resetUrl starting with %q", params, wantResetURLPrefix)
	}
	// The link must carry the plaintext whose hash is stored, so it can be redeemed.
	plain := passwordresettoken.NewToken(strings.TrimPrefix(resetURL, wantResetURLPrefix))
	if plain.Hash() != stored.TokenHash() {
		t.Error("the token in resetUrl does not hash to the stored token hash")
	}
}

func TestRequestPasswordResetCommand_Execute_UnknownEmail_DoesNothing(t *testing.T) {
	f := newResetRequestFixture(t)
	f.users.EXPECT().FindByEmail(gomock.Any(), f.login.email).Return(nil, user.ErrUserNotFound)

	if err := f.request(loginTestEmail); err != nil {
		t.Errorf("Execute() error = %v, want nil so the response does not reveal registration", err)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
	}
}

func TestRequestPasswordResetCommand_Execute_UserDeletedBeforeRowLock_DoesNothing(t *testing.T) {
	f := newResetRequestFixture(t)
	u := f.login.user(t, uuid.New(), userState{})
	f.users.EXPECT().FindByEmail(gomock.Any(), f.login.email).Return(u, nil)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(nil, user.ErrUserNotFound)

	if err := f.request(loginTestEmail); err != nil {
		t.Errorf("Execute() error = %v, want nil", err)
	}
	if f.tx.result != nil {
		t.Errorf("transaction returned %v, want nil", f.tx.result)
	}
}

func TestRequestPasswordResetCommand_Execute_InvalidEmailFormat_ReturnsEmailValidationError(t *testing.T) {
	f := newResetRequestFixture(t)
	// "a@b" passes the OpenAPI email format (net/mail) but fails user.NewEmail.
	err := f.request("a@b")
	ve, ok := errors.AsType[*domain.ValidationError](err)
	if !ok {
		t.Fatalf("expected *ValidationError, got %T: %v", err, err)
	}
	if len(ve.Details) != 1 || ve.Details[0].Field != "email" || ve.Details[0].Code != user.CodeInvalidEmailFormat {
		t.Errorf("expected email INVALID_FORMAT detail, got %+v", ve.Details)
	}
}

func TestRequestPasswordResetCommand_Execute_FindByEmailFails_ReturnsError(t *testing.T) {
	f := newResetRequestFixture(t)
	f.users.EXPECT().FindByEmail(gomock.Any(), f.login.email).Return(nil, errDBFailure)

	if err := f.request(loginTestEmail); !errors.Is(err, errDBFailure) {
		t.Errorf("expected errDBFailure, got %v", err)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
	}
}

func TestRequestPasswordResetCommand_Execute_StorageFailsInTransaction_ReturnsError(t *testing.T) {
	tests := []struct {
		name  string
		setup func(f *resetRequestFixture, u user.User)
	}{
		{"row lock", func(f *resetRequestFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(nil, errDBFailure)
		}},
		{"delete old token", func(f *resetRequestFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
			f.tokens.EXPECT().DeleteByUserID(inTxMatcher{}, u.ID()).Return(errDBFailure)
		}},
		{"create token", func(f *resetRequestFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
			f.tokens.EXPECT().DeleteByUserID(inTxMatcher{}, u.ID()).Return(nil)
			f.tokens.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}},
		{"create notification", func(f *resetRequestFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
			f.tokens.EXPECT().DeleteByUserID(inTxMatcher{}, u.ID()).Return(nil)
			f.tokens.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(nil)
			f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newResetRequestFixture(t)
			u := f.login.user(t, uuid.New(), userState{})
			f.users.EXPECT().FindByEmail(gomock.Any(), f.login.email).Return(u, nil)
			tt.setup(f, u)

			if err := f.request(loginTestEmail); !errors.Is(err, errDBFailure) {
				t.Errorf("expected errDBFailure, got %v", err)
			}
			if !errors.Is(f.tx.result, errDBFailure) {
				t.Errorf("transaction returned %v, want errDBFailure so it rolls back", f.tx.result)
			}
		})
	}
}
