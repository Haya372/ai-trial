package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

func restoreWithHash(t *testing.T, id uuid.UUID, hash string, failedCount int, lockedUntil *time.Time) user.User {
	t.Helper()
	u, err := user.Restore(user.RestoreParams{
		ID: id, Email: user.Email(loginTestEmail), DisplayName: "U",
		PasswordHash: hash, FailedLoginCount: failedCount, LockedUntil: lockedUntil,
	})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	return u
}

func TestJudgeLockedRow(t *testing.T) {
	id := uuid.New()
	future := fixedNow.Add(time.Minute)
	past := fixedNow.Add(-time.Minute)
	compared := restoreWithHash(t, id, "$2a$10$compared", 0, nil)

	tests := []struct {
		name    string
		current user.User
		want    authuc.LockedRowVerdict
	}{
		{"unlocked and unchanged", restoreWithHash(t, id, "$2a$10$compared", 2, nil), authuc.LockedRowAccepted},
		{"lock expired", restoreWithHash(t, id, "$2a$10$compared", 0, &past), authuc.LockedRowAccepted},
		{"locked", restoreWithHash(t, id, "$2a$10$compared", 0, &future), authuc.LockedRowLocked},
		{"locked and changed", restoreWithHash(t, id, "$2a$10$reset", 0, &future), authuc.LockedRowLocked},
		{"password reset after comparison", restoreWithHash(t, id, "$2a$10$reset", 0, nil),
			authuc.LockedRowPasswordChanged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := authuc.JudgeLockedRow(tt.current, compared, fixedNow); got != tt.want {
				t.Errorf("JudgeLockedRow() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSessionStarter_Start_WithoutFailures_CreatesSessionOnly(t *testing.T) {
	ctrl := gomock.NewController(t)
	users := usermock.NewMockRepository(ctrl)
	sessions := sessionmock.NewMockRepository(ctrl)
	current := restoreWithHash(t, uuid.New(), "$2a$10$h", 0, nil)

	users.EXPECT().Update(gomock.Any(), gomock.Any()).Times(0)
	sessions.EXPECT().Create(gomock.Any(), current.ID(), gomock.Any(), gomock.Any()).Return(nil, nil)

	out, err := authuc.NewSessionStarter(users, sessions).Start(context.Background(), current, fixedNow)
	if err != nil {
		t.Fatalf("Start() unexpected error: %v", err)
	}
	if out.User.ID() != current.ID() || out.SessionToken.String() == "" {
		t.Errorf("Start() = %+v, want the user and a session token", out)
	}
}

func TestSessionStarter_Start_WithFailures_ClearsThemBeforeSession(t *testing.T) {
	ctrl := gomock.NewController(t)
	users := usermock.NewMockRepository(ctrl)
	sessions := sessionmock.NewMockRepository(ctrl)
	past := fixedNow.Add(-time.Minute)
	current := restoreWithHash(t, uuid.New(), "$2a$10$h", 3, &past)

	gomock.InOrder(
		users.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, u user.User) error {
			if u.FailedLoginCount() != 0 || u.LockedUntil() != nil {
				t.Errorf("Update() got count=%d lockedUntil=%v, want cleared", u.FailedLoginCount(), u.LockedUntil())
			}
			return nil
		}),
		sessions.EXPECT().Create(gomock.Any(), current.ID(), gomock.Any(), gomock.Any()).Return(nil, nil),
	)

	if _, err := authuc.NewSessionStarter(users, sessions).Start(context.Background(), current, fixedNow); err != nil {
		t.Fatalf("Start() unexpected error: %v", err)
	}
}
