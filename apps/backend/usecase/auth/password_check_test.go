package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	notificationmock "github.com/Haya372/ai-trial/backend/domain/emailnotification/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

func newCheckFixtureUser(t *testing.T, failedCount int) user.User {
	t.Helper()
	hashes, err := hashOf()
	if err != nil {
		t.Fatalf("hashOf: %v", err)
	}
	u, err := user.Restore(user.RestoreParams{
		ID: uuid.New(), Email: user.Email(loginTestEmail), DisplayName: "U",
		PasswordHash: hashes[testPassword], FailedLoginCount: failedCount,
	})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	return u
}

func TestComparePasswordOnce_CorrectPassword_ReturnsNil(t *testing.T) {
	u := newCheckFixtureUser(t, 0)
	if err := authuc.ComparePasswordOnce(u, testPassword); err != nil {
		t.Errorf("expected nil, got %v", err)
	}
}

func TestComparePasswordOnce_WrongPassword_ReturnsMismatch(t *testing.T) {
	u := newCheckFixtureUser(t, 0)
	if err := authuc.ComparePasswordOnce(u, wrongPassword); !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
}

func TestComparePasswordOnce_MalformedPassword_ReturnsMismatchAfterDummyCompare(t *testing.T) {
	u := newCheckFixtureUser(t, 0)

	start := time.Now()
	err := authuc.ComparePasswordOnce(u, malformedPassword)
	elapsed := time.Since(start)

	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
	if elapsed < minBcryptDuration {
		t.Errorf("took %v, want at least %v so a bcrypt comparison ran", elapsed, minBcryptDuration)
	}
}

func TestComparePasswordOnce_PasswordlessAccount_ReturnsMismatch(t *testing.T) {
	u, err := user.Restore(user.RestoreParams{ID: uuid.New(), Email: user.Email(loginTestEmail), DisplayName: "U"})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if err := authuc.ComparePasswordOnce(u, testPassword); !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
}

func newLoginFailureRecorder(
	t *testing.T, users *usermock.MockRepository, notifs *notificationmock.MockRepository,
) *authuc.LoginFailureRecorder {
	t.Helper()
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry: %v", err)
	}
	origin, err := authuc.NewWebAppOrigin(loginTestOrigin)
	if err != nil {
		t.Fatalf("NewWebAppOrigin: %v", err)
	}
	return authuc.NewLoginFailureRecorder(users, notifs, registry, origin, testutil.FixedClock{Time: fixedNow})
}

func TestLoginFailureRecorder_Record_IncrementsFailureCount(t *testing.T) {
	ctrl := gomock.NewController(t)
	u := newCheckFixtureUser(t, 1)

	users := usermock.NewMockRepository(ctrl)
	notifs := notificationmock.NewMockRepository(ctrl)
	var updated user.User
	users.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, uu user.User) error {
		updated = uu
		return nil
	})

	r := newLoginFailureRecorder(t, users, notifs)
	if err := r.Record(context.Background(), u, u); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.FailedLoginCount() != 2 {
		t.Errorf("FailedLoginCount() = %d, want 2", updated.FailedLoginCount())
	}
	if updated.LockedUntil() != nil {
		t.Errorf("LockedUntil() = %v, want nil", updated.LockedUntil())
	}
}

func TestLoginFailureRecorder_Record_FifthFailure_LocksAndRequestsEmail(t *testing.T) {
	ctrl := gomock.NewController(t)
	u := newCheckFixtureUser(t, 4)

	users := usermock.NewMockRepository(ctrl)
	notifs := notificationmock.NewMockRepository(ctrl)
	users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)
	notifs.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)

	r := newLoginFailureRecorder(t, users, notifs)
	if err := r.Record(context.Background(), u, u); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoginFailureRecorder_Record_UpdateFails_ReturnsError(t *testing.T) {
	ctrl := gomock.NewController(t)
	u := newCheckFixtureUser(t, 0)

	users := usermock.NewMockRepository(ctrl)
	notifs := notificationmock.NewMockRepository(ctrl)
	users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(errDBFailure)

	r := newLoginFailureRecorder(t, users, notifs)
	if err := r.Record(context.Background(), u, u); !errors.Is(err, errDBFailure) {
		t.Errorf("expected errDBFailure, got %v", err)
	}
}
