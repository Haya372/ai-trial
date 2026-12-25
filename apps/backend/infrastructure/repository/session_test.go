//go:build integration

package repository_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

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
		return sessRepo.Create(ctx, u.ID(), token.Hash(), expiresAt, session.IssuedViaPassword)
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
		return sessRepo.Create(ctx, u.ID(), token.Hash(), expiresAt, session.IssuedViaPassword)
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
		return sessRepo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour), session.IssuedViaPassword)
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
		return sessRepo.Create(ctx, u.ID(), token.Hash(), expiresAt, session.IssuedViaPassword)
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
		return sessRepo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour), session.IssuedViaPassword)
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
			return sessRepo.Create(ctx, u.ID(), tk.Hash(), time.Now().Add(time.Hour), session.IssuedViaPassword)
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
		return sessRepo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour), session.IssuedViaPassword)
	})
	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		_, err := sessRepo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour), session.IssuedViaPassword)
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
			return sessRepo.Create(ctx, u.ID(), tk.Hash(), time.Now().Add(time.Hour), session.IssuedViaPassword)
		})
	}
	otherToken := session.NewToken("other-user-token")
	inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return sessRepo.Create(ctx, other.ID(), otherToken.Hash(), time.Now().Add(time.Hour), session.IssuedViaPassword)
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
		return repo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour), session.IssuedViaPassword)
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
	inTx(t, func(ctx context.Context) error {
		return repo.DeleteByTokenHash(ctx, deleted.Hash())
	})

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

func TestSessionRepository_LockByID(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "lock@example.com")
	kept, deleted := session.NewToken("lock-kept"), session.NewToken("lock-deleted")
	keptSession := createTestSession(t, repo, u, kept)
	deletedSession := createTestSession(t, repo, u, deleted)
	inTx(t, func(ctx context.Context) error {
		return repo.DeleteByTokenHash(ctx, deleted.Hash())
	})

	for _, tt := range []struct {
		name string
		s    session.Session
		want bool
	}{
		{"stored session", keptSession, true},
		{"deleted session", deletedSession, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got bool
			inTx(t, func(ctx context.Context) error {
				var err error
				got, err = repo.LockByID(ctx, tt.s.ID())
				return err
			})
			if got != tt.want {
				t.Errorf("LockByID() = %v, want %v", got, tt.want)
			}
		})
	}
}

// The lock is what keeps a concurrent logout from deleting the session
// before a row referencing it is saved (SPEC-016).
func TestSessionRepository_LockByID_blocksDeleteUntilCommit(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "lock-block@example.com")
	s := createTestSession(t, repo, u, session.NewToken("lock-block"))

	inTx(t, func(ctx context.Context) error {
		if locked, err := repo.LockByID(ctx, s.ID()); err != nil || !locked {
			t.Fatalf("LockByID() = %v, %v, want true", locked, err)
		}
		var pgErr *pgconn.PgError
		if err := deleteSessionWithLockTimeout(t, s.ID()); !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
			t.Errorf("delete while locked error = %v, want lock_not_available (55P03)", err)
		}
		return nil
	})

	if err := deleteSessionWithLockTimeout(t, s.ID()); err != nil {
		t.Errorf("delete after commit error = %v, want nil", err)
	}
}

// deleteSessionWithLockTimeout deletes the session on another connection,
// giving up quickly instead of waiting for a lock.
func deleteSessionWithLockTimeout(t *testing.T, id uuid.UUID) error {
	t.Helper()
	tx, err := testPool.Begin(context.Background())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() {
		if err := tx.Rollback(context.Background()); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Errorf("rollback: %v", err)
		}
	}()
	if _, err := tx.Exec(context.Background(), "SET LOCAL lock_timeout = '100ms'"); err != nil {
		t.Fatalf("set lock_timeout: %v", err)
	}
	if _, err := tx.Exec(context.Background(), "DELETE FROM sessions WHERE id = $1", id); err != nil {
		return err
	}
	return tx.Commit(context.Background())
}

func TestSessionRepository_LockByID_requiresTransaction(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)

	if _, err := repo.LockByID(context.Background(), uuid.New()); err == nil {
		t.Error("LockByID outside a transaction error = nil, want an error")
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
	_, err := sessRepo.Create(context.Background(), u.ID(), hash, time.Now().Add(time.Hour), session.IssuedViaPassword)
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

func TestSessionRepository_Create_PersistsIssuedVia(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "issued-via@example.com")

	for _, via := range []session.IssuedVia{session.IssuedViaPassword, session.IssuedViaSSO} {
		t.Run(string(via), func(t *testing.T) {
			token := session.NewToken("issued-via-" + string(via))
			created := inTxValue(t, func(ctx context.Context) (session.Session, error) {
				return repo.Create(ctx, u.ID(), token.Hash(), time.Now().Add(time.Hour), via)
			})
			if got := created.IssuedVia(); got != via {
				t.Errorf("created: IssuedVia() = %q, want %q", got, via)
			}

			var stored string
			if err := testPool.QueryRow(context.Background(),
				`SELECT issued_via FROM sessions WHERE id = $1`, created.ID(),
			).Scan(&stored); err != nil {
				t.Fatalf("select issued_via: %v", err)
			}
			if stored != string(via) {
				t.Errorf("stored issued_via = %q, want %q", stored, via)
			}

			found := findTestSession(t, repo, token)
			if found == nil {
				t.Fatal("expected session, got nil")
			}
			if got := found.IssuedVia(); got != via {
				t.Errorf("found: IssuedVia() = %q, want %q", got, via)
			}
		})
	}
}

func TestSessionRepository_Create_UnknownIssuedVia_ReturnsErrorAndWritesNothing(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "unknown-issued-via@example.com")

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		_, err := repo.Create(ctx, u.ID(), session.NewToken("unknown-issued-via").Hash(),
			time.Now().Add(time.Hour), session.IssuedVia("magic_link"))
		return err
	})
	if err == nil {
		t.Fatal("expected an error for an unknown issued_via")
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

// Rows written before the column existed are filled with the default
// (SPEC-016: they were all issued by password login).
func TestSessionRepository_FindActiveByTokenHash_RowWithoutIssuedVia_IsPassword(t *testing.T) {
	setupTest(t)
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createSessionTestUser(t, "default-issued-via@example.com")
	token := session.NewToken("default-issued-via")
	if _, err := testPool.Exec(context.Background(),
		`INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
		u.ID(), token.Hash().String(), time.Now().Add(time.Hour),
	); err != nil {
		t.Fatalf("insert session: %v", err)
	}

	found := findTestSession(t, repo, token)
	if found == nil {
		t.Fatal("expected session, got nil")
	}
	if got := found.IssuedVia(); got != session.IssuedViaPassword {
		t.Errorf("IssuedVia() = %q, want %q", got, session.IssuedViaPassword)
	}
}

const sessionsIssuedViaMigrationVersion = 20

type sessionsColumn struct {
	columnDefault string
	isNullable    string
}

// findIssuedViaColumn returns nil when sessions has no issued_via column.
func findIssuedViaColumn(t *testing.T) *sessionsColumn {
	t.Helper()
	var c sessionsColumn
	err := testPool.QueryRow(context.Background(),
		`SELECT column_default, is_nullable FROM information_schema.columns
		 WHERE table_name = 'sessions' AND column_name = 'issued_via'`).Scan(&c.columnDefault, &c.isNullable)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		t.Fatalf("select column: %v", err)
	}
	return &c
}

func TestSessionsIssuedViaMigration_UpFillsExistingRowsAndDownDropsColumn(t *testing.T) {
	setupTest(t)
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
	})

	if err := mg.Migrate(sessionsIssuedViaMigrationVersion - 1); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	if findIssuedViaColumn(t) != nil {
		t.Fatal("expected sessions.issued_via to be dropped after down")
	}

	u := createSessionTestUser(t, "issued-via-migration@example.com")
	var id string
	if err := testPool.QueryRow(context.Background(),
		`INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3) RETURNING id`,
		u.ID(), session.NewToken("issued-via-migration").Hash().String(), time.Now().Add(time.Hour),
	).Scan(&id); err != nil {
		t.Fatalf("insert session: %v", err)
	}

	if err := mg.Migrate(sessionsIssuedViaMigrationVersion); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	col := findIssuedViaColumn(t)
	if col == nil {
		t.Fatal("expected sessions.issued_via after up")
	}
	if col.isNullable != "NO" {
		t.Errorf("is_nullable = %q, want NO", col.isNullable)
	}
	if col.columnDefault != "'password'::text" {
		t.Errorf("column_default = %q, want 'password'::text", col.columnDefault)
	}
	var issuedVia string
	if err := testPool.QueryRow(context.Background(),
		`SELECT issued_via FROM sessions WHERE id = $1`, id,
	).Scan(&issuedVia); err != nil {
		t.Fatalf("select issued_via: %v", err)
	}
	if issuedVia != "password" {
		t.Errorf("existing row issued_via = %q, want password", issuedVia)
	}
}
