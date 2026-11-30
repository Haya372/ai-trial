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
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

func TestSignupCommand_Execute_ValidInput_ReturnsAuthOutput(t *testing.T) {
	ctrl := gomock.NewController(t)

	fixedUserID := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	email, err := user.NewEmail(testEmail)
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}

	mockUserRepo := usermock.NewMockRepository(ctrl)
	mockSessRepo := sessionmock.NewMockRepository(ctrl)

	u := user.New(fixedUserID, email, "test", user.NewPasswordFromHash("hash"))

	mockUserRepo.EXPECT().
		Create(gomock.Any(), email, "test", gomock.Any()).
		Return(u, nil)
	storedHash := captureSessionCreate(mockSessRepo, fixedUserID, fixedNow.Add(30*24*time.Hour))

	cmd := authuc.NewSignupCommand(
		mockUserRepo, mockSessRepo, &testutil.StubTxManager{}, testutil.FixedClock{Time: fixedNow},
	)
	out, err := cmd.Execute(context.Background(), authuc.SignupInput{
		Email:    testEmail,
		Password: testPassword,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.User.Email() != email {
		t.Errorf("expected email %v, got %v", email, out.User.Email())
	}
	if out.SessionToken.String() == "" {
		t.Fatal("expected a plaintext session token in the output")
	}
	if storedHash.String() != out.SessionToken.Hash().String() {
		t.Errorf("repository received hash %q, want hash of the returned token %q",
			storedHash.String(), out.SessionToken.Hash().String())
	}
}

func TestSignupCommand_Execute_DisplayNameDefaultsToEmailLocalPart(t *testing.T) {
	ctrl := gomock.NewController(t)
	email, err := user.NewEmail("hello@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}

	mockUserRepo := usermock.NewMockRepository(ctrl)
	mockSessRepo := sessionmock.NewMockRepository(ctrl)

	u := user.New(uuid.New(), email, "hello", user.NewPasswordFromHash("hash"))
	mockUserRepo.EXPECT().
		Create(gomock.Any(), email, "hello", gomock.Any()).
		Return(u, nil)
	captureSessionCreate(mockSessRepo, u.ID(), fixedNow.Add(30*24*time.Hour))

	cmd := authuc.NewSignupCommand(
		mockUserRepo, mockSessRepo, &testutil.StubTxManager{}, testutil.FixedClock{Time: fixedNow},
	)
	_, err = cmd.Execute(context.Background(), authuc.SignupInput{
		Email:    "hello@example.com",
		Password: testPassword,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSignupCommand_Execute_InvalidEmail_ReturnsValidationError(t *testing.T) {
	ctrl := gomock.NewController(t)
	cmd := authuc.NewSignupCommand(
		usermock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		&testutil.StubTxManager{},
		testutil.FixedClock{},
	)
	_, err := cmd.Execute(context.Background(), authuc.SignupInput{
		Email:    "not-an-email",
		Password: testPassword,
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if _, ok := errors.AsType[*domain.ValidationError](err); !ok {
		t.Errorf("expected *ValidationError, got %T: %v", err, err)
	}
}

func TestSignupCommand_Execute_ShortPassword_ReturnsValidationError(t *testing.T) {
	ctrl := gomock.NewController(t)
	cmd := authuc.NewSignupCommand(
		usermock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		&testutil.StubTxManager{},
		testutil.FixedClock{},
	)
	_, err := cmd.Execute(context.Background(), authuc.SignupInput{
		Email:    testEmail,
		Password: "Ab1!",
	})
	if _, ok := errors.AsType[*domain.ValidationError](err); !ok {
		t.Errorf("expected *ValidationError, got %T: %v", err, err)
	}
}

func TestSignupCommand_Execute_PasswordMissingComplexity_ReturnsValidationError(t *testing.T) {
	ctrl := gomock.NewController(t)
	cmd := authuc.NewSignupCommand(
		usermock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		&testutil.StubTxManager{},
		testutil.FixedClock{},
	)
	_, err := cmd.Execute(context.Background(), authuc.SignupInput{
		Email:    testEmail,
		Password: "alllowercase",
	})
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Errorf("expected *ValidationError, got %T: %v", err, err)
	}
	if len(ve.Details) == 0 || ve.Details[0].Code != user.CodePasswordInsufficientComplexity {
		t.Errorf("expected INSUFFICIENT_COMPLEXITY, got %v", ve.Details)
	}
}

func TestSignupCommand_Execute_TooLongDisplayName_ReturnsValidationError(t *testing.T) {
	ctrl := gomock.NewController(t)
	cmd := authuc.NewSignupCommand(
		usermock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		&testutil.StubTxManager{},
		testutil.FixedClock{},
	)
	_, err := cmd.Execute(context.Background(), authuc.SignupInput{
		Email:       testEmail,
		Password:    testPassword,
		DisplayName: strings.Repeat("a", 51),
	})
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Errorf("expected *ValidationError, got %T: %v", err, err)
	}
	if len(ve.Details) == 0 || ve.Details[0].Field != "displayName" {
		t.Errorf("expected displayName validation error, got %v", ve.Details)
	}
}

func TestSignupCommand_Execute_EmailTaken_ReturnsEmailTakenError(t *testing.T) {
	ctrl := gomock.NewController(t)
	email, err := user.NewEmail("dup@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}

	mockUserRepo := usermock.NewMockRepository(ctrl)
	mockSessRepo := sessionmock.NewMockRepository(ctrl)

	mockUserRepo.EXPECT().
		Create(gomock.Any(), email, gomock.Any(), gomock.Any()).
		Return(nil, user.ErrEmailTaken)

	cmd := authuc.NewSignupCommand(mockUserRepo, mockSessRepo, &testutil.StubTxManager{}, testutil.FixedClock{})
	_, err = cmd.Execute(context.Background(), authuc.SignupInput{
		Email:    "dup@example.com",
		Password: testPassword,
	})
	if !errors.Is(err, user.ErrEmailTaken) {
		t.Errorf("expected ErrEmailTaken, got %v", err)
	}
}
