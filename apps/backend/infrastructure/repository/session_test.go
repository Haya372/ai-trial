//go:build integration

package repository_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func createSessionTestUser(t *testing.T, email string) user.User {
	t.Helper()
	userRepo := repository.NewUserRepository(testPool, testTracerProvider)
	e, err := user.NewEmail(email)
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	password, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	return inTxValue(t, func(ctx context.Context) (user.User, error) {
		return userRepo.Create(ctx, e, "Sess User", password)
	})
}

func TestSessionRepository_Create_and_FindActiveByTokenHash(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "sess@example.com")

	token := session.NewToken("create-find-token")
	expiresAt := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Microsecond)
	sess := inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return sessRepo.Create(ctx, u.ID(), token.Hash(), expiresAt)
	})
	if sess.UserID() != u.ID() {
		t.Errorf("expected user ID %v, got %v", u.ID(), sess.UserID())
	}

	found, err := sessRepo.FindActiveByTokenHash(context.Background(), token.Hash())
	if err != nil {
		t.Fatalf("find session: %v", err)
	}
	if found == nil {
		t.Fatal("expected session, got nil")
	}
	if found.ID() != sess.ID() {
		t.Errorf("expected session ID %v, got %v", sess.ID(), found.ID())
	}
}

func TestSessionRepository_Create_storesOnlyTheHash(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "hash-only@example.com")

	token := session.NewToken("plaintext-must-not-be-stored")
	expiresAt := time.Now().Add(time.Hour)
	inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return sessRepo.Create(ctx, u.ID(), token.Hash(), expiresAt)
	})

	var plaintextRows int
	err := testPool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM sessions WHERE token_hash = $1 OR id::text = $1`, token.String(),
	).Scan(&plaintextRows)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if plaintextRows != 0 {
		t.Errorf("plaintext token must not be stored, found %d matching rows", plaintextRows)
	}

	var hashRows int
	err = testPool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM sessions WHERE token_hash = $1`, token.Hash().String(),
	).Scan(&hashRows)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if hashRows != 1 {
		t.Errorf("expected 1 row stored under the token hash, got %d", hashRows)
	}
}

func TestSessionRepository_FindActiveByTokenHash_unknownHash_returnsNil(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)

	found, err := sessRepo.FindActiveByTokenHash(context.Background(), session.NewToken("unknown").Hash())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found != nil {
		t.Error("expected nil for an unknown token hash")
	}
}

func TestSessionRepository_FindActiveByTokenHash_plaintextToken_returnsNil(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "plaintext-lookup@example.com")

	token := session.NewToken("lookup-by-plaintext")
	inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return sessRepo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour))
	})

	// Looking up by the plaintext value (as if it were a hash) must not match.
	found, err := sessRepo.FindActiveByTokenHash(context.Background(), session.NewTokenHash(token.String()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found != nil {
		t.Error("expected nil when looking up by the plaintext token")
	}
}

func TestSessionRepository_FindActiveByTokenHash_expiredSession_returnsNil(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "expired-active@example.com")

	token := session.NewToken("expired-token")
	expiresAt := time.Now().Add(-1 * time.Hour).UTC().Truncate(time.Microsecond)
	inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return sessRepo.Create(ctx, u.ID(), token.Hash(), expiresAt)
	})

	found, err := sessRepo.FindActiveByTokenHash(context.Background(), token.Hash())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found != nil {
		t.Error("expected nil for expired session, but found one")
	}
}

func TestSessionRepository_DeleteByTokenHash_removesSession(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "del@example.com")

	token := session.NewToken("delete-token")
	inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return sessRepo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour))
	})

	inTx(t, func(ctx context.Context) error {
		return sessRepo.DeleteByTokenHash(ctx, token.Hash())
	})

	found, err := sessRepo.FindActiveByTokenHash(context.Background(), token.Hash())
	if err != nil {
		t.Fatalf("unexpected error after delete: %v", err)
	}
	if found != nil {
		t.Error("expected nil session after delete, but found one")
	}
}

func TestSessionRepository_DeleteByTokenHash_onlyRemovesMatchingSession(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "del-other@example.com")

	keep := session.NewToken("keep-token")
	remove := session.NewToken("remove-token")
	for _, tk := range []session.Token{keep, remove} {
		inTxValue(t, func(ctx context.Context) (session.Session, error) {
			return sessRepo.Create(ctx, u.ID(), tk.Hash(), time.Now().Add(time.Hour))
		})
	}

	inTx(t, func(ctx context.Context) error {
		return sessRepo.DeleteByTokenHash(ctx, remove.Hash())
	})

	found, err := sessRepo.FindActiveByTokenHash(context.Background(), keep.Hash())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found == nil {
		t.Error("expected the other session to remain")
	}
}

func TestSessionRepository_Create_duplicateTokenHash_returnsError(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "dup@example.com")

	token := session.NewToken("duplicate-token")
	inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return sessRepo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour))
	})
	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		_, err := sessRepo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour))
		return err
	})
	if err == nil {
		t.Fatal("expected a unique-constraint error for a duplicate token hash")
	}
}

func TestSessionRepository_DeleteByUserID_keepsOtherUsersSessions(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "del-user@example.com")
	other := createSessionTestUser(t, "del-user-other@example.com")

	mine := []session.Token{session.NewToken("user-token-1"), session.NewToken("user-token-2")}
	for _, tk := range mine {
		inTxValue(t, func(ctx context.Context) (session.Session, error) {
			return sessRepo.Create(ctx, u.ID(), tk.Hash(), time.Now().Add(time.Hour))
		})
	}
	otherToken := session.NewToken("other-user-token")
	inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return sessRepo.Create(ctx, other.ID(), otherToken.Hash(), time.Now().Add(time.Hour))
	})

	inTx(t, func(ctx context.Context) error {
		return sessRepo.DeleteByUserID(ctx, u.ID())
	})

	for _, tk := range mine {
		found, err := sessRepo.FindActiveByTokenHash(context.Background(), tk.Hash())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if found != nil {
			t.Errorf("expected session %s to be deleted", tk.String())
		}
	}
	found, err := sessRepo.FindActiveByTokenHash(context.Background(), otherToken.Hash())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found == nil {
		t.Error("expected the other user's session to remain")
	}
}

func createTestSession(t *testing.T, repo session.Repository, u user.User, token session.Token) session.Session {
	t.Helper()
	return inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return repo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour))
	})
}

func findTestSession(t *testing.T, repo session.Repository, token session.Token) session.Session {
	t.Helper()
	s, err := repo.FindActiveByTokenHash(context.Background(), token.Hash())
	if err != nil {
		t.Fatalf("find session: %v", err)
	}
	return s
}

func TestSessionRepository_NewSession_IsNotReauthenticated(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	token := session.NewToken("not-reauthenticated")
	created := createTestSession(t, repo, createSessionTestUser(t, "not-reauth@example.com"), token)

	if at := created.ReauthenticatedAt(); at != nil {
		t.Errorf("created: got reauthenticated at %v, want nil", *at)
	}
	found := findTestSession(t, repo, token)
	if found == nil {
		t.Fatal("expected session, got nil")
	}
	if at := found.ReauthenticatedAt(); at != nil {
		t.Errorf("found: got reauthenticated at %v, want nil", *at)
	}
}

func TestSessionRepository_Update_PersistsReauthenticatedAtOfThatSessionOnly(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "reauth@example.com")
	token, otherToken := session.NewToken("reauth"), session.NewToken("reauth-other")
	s := createTestSession(t, repo, u, token)
	createTestSession(t, repo, u, otherToken)
	first := time.Now().Truncate(time.Microsecond)

	for _, at := range []time.Time{first, first.Add(time.Minute)} {
		inTx(t, func(ctx context.Context) error {
			return repo.Update(ctx, s.MarkReauthenticated(at))
		})
		found := findTestSession(t, repo, token)
		if found == nil {
			t.Fatal("expected session, got nil")
		}
		if got := found.ReauthenticatedAt(); got == nil || !got.Equal(at) {
			t.Errorf("got reauthenticated at %v, want %v", got, at)
		}
	}

	other := findTestSession(t, repo, otherToken)
	if other == nil {
		t.Fatal("expected the other session, got nil")
	}
	if got := other.ReauthenticatedAt(); got != nil {
		t.Errorf("other session: got reauthenticated at %v, want nil", *got)
	}
}

func TestSessionRepository_Update_DeletedSession_ReturnsErrSessionNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	token := session.NewToken("update-deleted")
	s := createTestSession(t, repo, createSessionTestUser(t, "update-deleted@example.com"), token)
	inTx(t, func(ctx context.Context) error {
		return repo.DeleteByTokenHash(ctx, token.Hash())
	})

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.Update(ctx, s.MarkReauthenticated(time.Now()))
	})
	if !errors.Is(err, session.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

func TestSessionRepository_DeleteOthersByUserID_KeepsGivenSessionAndOtherUsersSessions(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "del-others@example.com")
	otherUser := createSessionTestUser(t, "del-others-other@example.com")
	keep, otherUsers := session.NewToken("keep"), session.NewToken("other-users")
	removed := []session.Token{session.NewToken("removed-1"), session.NewToken("removed-2")}
	current := createTestSession(t, repo, u, keep)
	createTestSession(t, repo, otherUser, otherUsers)
	for _, tk := range removed {
		createTestSession(t, repo, u, tk)
	}

	inTx(t, func(ctx context.Context) error {
		return repo.DeleteOthersByUserID(ctx, u.ID(), current.ID())
	})

	for _, tk := range removed {
		if findTestSession(t, repo, tk) != nil {
			t.Errorf("expected session %s to be deleted", tk.String())
		}
	}
	for _, tk := range []session.Token{keep, otherUsers} {
		if findTestSession(t, repo, tk) == nil {
			t.Errorf("expected session %s to remain", tk.String())
		}
	}
}

func TestSessionRepository_DeleteOthersByUserID_NoOtherSessions_Succeeds(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "only-session@example.com")
	token := session.NewToken("only-session")
	current := createTestSession(t, repo, u, token)

	inTx(t, func(ctx context.Context) error {
		return repo.DeleteOthersByUserID(ctx, u.ID(), current.ID())
	})
	if findTestSession(t, repo, token) == nil {
		t.Error("expected the given session to remain")
	}
}

func TestSessionRepository_ExistsByID(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "exists@example.com")
	kept, deleted := session.NewToken("exists-kept"), session.NewToken("exists-deleted")
	keptSession := createTestSession(t, repo, u, kept)
	deletedSession := createTestSession(t, repo, u, deleted)
	if err := repo.DeleteByTokenHash(context.Background(), deleted.Hash()); err != nil {
		t.Fatalf("delete: %v", err)
	}

	for _, tt := range []struct {
		name string
		s    session.Session
		want bool
	}{
		{"stored session", keptSession, true},
		{"deleted session", deletedSession, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.ExistsByID(context.Background(), tt.s.ID())
			if err != nil {
				t.Fatalf("exists: %v", err)
			}
			if got != tt.want {
				t.Errorf("ExistsByID() = %v, want %v", got, tt.want)
			}
		})
	}
}

const sessionsReauthenticatedAtMigrationVersion = 17

func reauthenticatedAtColumnExists(t *testing.T) bool {
	t.Helper()
	var exists bool
	err := testPool.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM information_schema.columns
		 WHERE table_name = 'sessions' AND column_name = 'reauthenticated_at')`).Scan(&exists)
	if err != nil {
		t.Fatalf("select column: %v", err)
	}
	return exists
}

func TestSessionsReauthenticatedAtMigration_DownDropsColumn(t *testing.T) {
	setupTest(t)
	if !reauthenticatedAtColumnExists(t) {
		t.Fatal("expected sessions.reauthenticated_at before down")
	}
	mg, err := migrate.New("file://../../db/migrations", testMigrateDSN)
	if err != nil {
		t.Fatalf("create migrate: %v", err)
	}
	t.Cleanup(func() {
		upErr := mg.Up()
		srcErr, dbErr := mg.Close()
		if upErr != nil && !errors.Is(upErr, migrate.ErrNoChange) {
			t.Fatalf("migrate up: %v", upErr)
		}
		if srcErr != nil || dbErr != nil {
			t.Errorf("close migrate: source %v, database %v", srcErr, dbErr)
		}
		if !reauthenticatedAtColumnExists(t) {
			t.Error("expected migrate up to recreate sessions.reauthenticated_at")
		}
	})

	if err := mg.Migrate(sessionsReauthenticatedAtMigrationVersion - 1); err != nil {
		t.Fatalf("migrate down: %v", err)
	}

	if reauthenticatedAtColumnExists(t) {
		t.Error("expected sessions.reauthenticated_at to be dropped after down")
	}
}

// ADR-047: a write outside a transaction must not fall back to the pool and
// commit on its own.
func TestSessionRepository_Create_outsideTransaction_returnsErrorAndWritesNothing(t *testing.T) {
	setupTest(t)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "outside-tx@example.com")

	hash := session.NewToken("outside-tx").Hash()
	_, err := sessRepo.Create(context.Background(), u.ID(), hash, time.Now().Add(time.Hour))
	if err == nil || !strings.Contains(err.Error(), "must be called inside a transaction") {
		t.Fatalf("expected the no-transaction error, got %v", err)
	}

	var count int
	if err := testPool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM sessions WHERE user_id = $1`, u.ID(),
	).Scan(&count); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 0 {
		t.Errorf("expected no session written, got %d", count)
	}
}
