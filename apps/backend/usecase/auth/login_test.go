package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

var fixedNow = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

const loginTestEmail = "u@ex.com"

// stubUser implements user.User with controlled ComparePassword behavior.
type stubUser struct {
	user.User // methods LoginCommand does not call are left unimplemented

	id          uuid.UUID
	email       user.Email
	displayName string
	compareErr  error
}

func (u *stubUser) ID() uuid.UUID                              { return u.id }
func (u *stubUser) Email() user.Email                          { return u.email }
func (u *stubUser) DisplayName() string                        { return u.displayName }
func (u *stubUser) ComparePassword(_ user.LoginPassword) error { return u.compareErr }

func TestLoginCommand_Execute_ValidCredentials_ReturnsAuthOutput(t *testing.T) {
	ctrl := gomock.NewController(t)

	fixedUserID := uuid.New()
	email, _ := user.NewEmail(loginTestEmail)

	stub := &stubUser{id: fixedUserID, email: email, displayName: "U", compareErr: nil}

	mockUserRepo := usermock.NewMockRepository(ctrl)
	mockSessRepo := sessionmock.NewMockRepository(ctrl)

	mockUserRepo.EXPECT().
		FindByEmail(gomock.Any(), email).
		Return(stub, nil)
	storedHash := captureSessionCreate(mockSessRepo, fixedUserID, fixedNow.Add(30*24*time.Hour))

	cmd := authuc.NewLoginCommand(mockUserRepo, mockSessRepo, testutil.FixedClock{Time: fixedNow})
	out, err := cmd.Execute(context.Background(), authuc.LoginInput{
		Email:    loginTestEmail,
		Password: testPassword,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.SessionToken.String() == "" {
		t.Fatal("expected a plaintext session token in the output")
	}
	if storedHash.String() != out.SessionToken.Hash().String() {
		t.Errorf("repository received hash %q, want hash of the returned token %q",
			storedHash.String(), out.SessionToken.Hash().String())
	}
	if storedHash.String() == out.SessionToken.String() {
		t.Error("repository must not receive the plaintext token")
	}
}

// captureSessionCreate expects one session Create call and records the token
// hash it receives, so tests can assert it matches the token returned to the caller.
func captureSessionCreate(
	repo *sessionmock.MockRepository, userID uuid.UUID, expiresAt time.Time,
) *session.TokenHash {
	var got session.TokenHash
	repo.EXPECT().
		Create(gomock.Any(), userID, gomock.Any(), expiresAt).
		DoAndReturn(func(_ context.Context, uid uuid.UUID, h session.TokenHash, exp time.Time) (session.Session, error) {
			got = h
			return session.New(uuid.New(), uid, exp), nil
		})
	return &got
}

func TestLoginCommand_Execute_WrongPassword_ReturnsPasswordMismatch(t *testing.T) {
	ctrl := gomock.NewController(t)

	email, _ := user.NewEmail(loginTestEmail)
	stub := &stubUser{id: uuid.New(), email: email, compareErr: user.ErrPasswordMismatch}

	mockUserRepo := usermock.NewMockRepository(ctrl)
	mockSessRepo := sessionmock.NewMockRepository(ctrl)

	mockUserRepo.EXPECT().
		FindByEmail(gomock.Any(), email).
		Return(stub, nil)

	cmd := authuc.NewLoginCommand(mockUserRepo, mockSessRepo, testutil.FixedClock{})
	_, err := cmd.Execute(context.Background(), authuc.LoginInput{
		Email:    loginTestEmail,
		Password: "WrongPass1!",
	})
	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
}

func TestLoginCommand_Execute_UnknownEmail_ReturnsUserNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)

	email, _ := user.NewEmail("no@ex.com")
	mockUserRepo := usermock.NewMockRepository(ctrl)

	mockUserRepo.EXPECT().
		FindByEmail(gomock.Any(), email).
		Return(nil, user.ErrUserNotFound)

	cmd := authuc.NewLoginCommand(mockUserRepo, sessionmock.NewMockRepository(ctrl), testutil.FixedClock{})
	_, err := cmd.Execute(context.Background(), authuc.LoginInput{
		Email:    "no@ex.com",
		Password: testPassword,
	})
	if !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
}

func TestLoginCommand_Execute_UnknownEmail_MalformedPassword_ReturnsPasswordMismatch(t *testing.T) {
	ctrl := gomock.NewController(t)

	email, _ := user.NewEmail("no@ex.com")
	mockUserRepo := usermock.NewMockRepository(ctrl)

	mockUserRepo.EXPECT().
		FindByEmail(gomock.Any(), email).
		Return(nil, user.ErrUserNotFound)

	cmd := authuc.NewLoginCommand(mockUserRepo, sessionmock.NewMockRepository(ctrl), testutil.FixedClock{})
	_, err := cmd.Execute(context.Background(), authuc.LoginInput{
		Email:    "no@ex.com",
		Password: "short",
	})
	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
}

func TestLoginCommand_Execute_KnownEmail_MalformedPassword_ReturnsPasswordMismatch(t *testing.T) {
	ctrl := gomock.NewController(t)

	email, _ := user.NewEmail(loginTestEmail)
	stub := &stubUser{id: uuid.New(), email: email}
	mockUserRepo := usermock.NewMockRepository(ctrl)

	mockUserRepo.EXPECT().
		FindByEmail(gomock.Any(), email).
		Return(stub, nil)

	cmd := authuc.NewLoginCommand(mockUserRepo, sessionmock.NewMockRepository(ctrl), testutil.FixedClock{})
	_, err := cmd.Execute(context.Background(), authuc.LoginInput{
		Email:    loginTestEmail,
		Password: "short",
	})
	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
}

func TestLoginCommand_Execute_InvalidEmailFormat_ReturnsEmailValidationError(t *testing.T) {
	ctrl := gomock.NewController(t)
	cmd := authuc.NewLoginCommand(
		usermock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		testutil.FixedClock{},
	)
	// "a@b" passes the OpenAPI email format (net/mail) but fails user.NewEmail.
	_, err := cmd.Execute(context.Background(), authuc.LoginInput{
		Email:    "a@b",
		Password: testPassword,
	})
	ve, ok := errors.AsType[*domain.ValidationError](err)
	if !ok {
		t.Fatalf("expected *ValidationError, got %T: %v", err, err)
	}
	if len(ve.Details) != 1 || ve.Details[0].Field != "email" || ve.Details[0].Code != user.CodeInvalidEmailFormat {
		t.Errorf("expected email INVALID_FORMAT detail, got %+v", ve.Details)
	}
}
