//go:build integration

package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

// issueResetToken truncates timestamps to microseconds, the precision of
// TIMESTAMPTZ, so restored values compare equal.
func issueResetToken(
	t *testing.T, userID uuid.UUID, now time.Time,
) (passwordresettoken.PasswordResetToken, passwordresettoken.Token) {
	t.Helper()
	tok, plain, err := passwordresettoken.Issue(userID, now.Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return tok, plain
}

func createResetTokenTestUser(t *testing.T) user.User {
	t.Helper()
	return createLockTestUser(t, repository.NewUserRepository(testPool, testTracerProvider))
}

func countResetTokens(t *testing.T, where string, args ...any) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM password_reset_tokens WHERE "+where, args...).Scan(&n); err != nil {
		t.Fatalf("count tokens: %v", err)
	}
	return n
}

func assertSameResetToken(t *testing.T, got, want passwordresettoken.PasswordResetToken) {
	t.Helper()
	if got.ID() != want.ID() || got.UserID() != want.UserID() || got.TokenHash() != want.TokenHash() ||
		!got.ExpiresAt().Equal(want.ExpiresAt()) || !got.CreatedAt().Equal(want.CreatedAt()) {
		t.Errorf("token mismatch: got {%v %v %v %v}, want {%v %v %v %v}",
			got.ID(), got.UserID(), got.ExpiresAt(), got.CreatedAt(),
			want.ID(), want.UserID(), want.ExpiresAt(), want.CreatedAt())
	}
}

func assertUniqueViolation(t *testing.T, err error, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" || pgErr.ConstraintName != constraint {
		t.Errorf("expected unique violation of %s, got %v", constraint, err)
	}
}

func TestPasswordResetTokenRepository_Create_ThenFindByTokenHash_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	tok, _ := issueResetToken(t, u.ID(), time.Now())

	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, tok)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := repo.FindByTokenHash(context.Background(), tok.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertSameResetToken(t, got, tok)
}

func TestPasswordResetTokenRepository_Create_StoresOnlyTheHash(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	tok, plain := issueResetToken(t, u.ID(), time.Now())

	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, tok)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	if n := countResetTokens(t, "token_hash = $1 OR id::text = $1", plain.String()); n != 0 {
		t.Errorf("plaintext token must not be stored, found %d rows", n)
	}
	if n := countResetTokens(t, "token_hash = $1", tok.TokenHash().String()); n != 1 {
		t.Errorf("expected 1 row with the hash, got %d", n)
	}
}

func TestPasswordResetTokenRepository_Create_DuplicateTokenHash_RejectedByUniqueConstraint(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	tok, _ := issueResetToken(t, u.ID(), time.Now())
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, tok)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	// Another user, so that only the token_hash constraint can reject it.
	dup, err := passwordresettoken.Restore(passwordresettoken.RestoreParams{
		ID: uuid.New(), UserID: createResetTokenTestUser(t).ID(), TokenHash: tok.TokenHash(),
		ExpiresAt: tok.ExpiresAt(), CreatedAt: tok.CreatedAt(),
	})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	err = runTx(func(ctx context.Context) error {
		return repo.Create(ctx, dup)
	})
	assertUniqueViolation(t, err, "password_reset_tokens_token_hash_key")
}

func TestPasswordResetTokenRepository_FindByTokenHash_ReturnsExpiredToken(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	tok, _ := issueResetToken(t, u.ID(), time.Now().Add(-time.Hour))
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, tok)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := repo.FindByTokenHash(context.Background(), tok.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if !got.IsExpired(time.Now()) {
		t.Error("expected the restored token to be expired")
	}
}

func TestPasswordResetTokenRepository_FindByTokenHash_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)

	_, err := repo.FindByTokenHash(context.Background(), passwordresettoken.NewToken("missing").Hash())
	if !errors.Is(err, passwordresettoken.ErrPasswordResetTokenNotFound) {
		t.Errorf("expected ErrPasswordResetTokenNotFound, got %v", err)
	}
}

func TestPasswordResetTokenRepository_FindByTokenHashForUpdate_ReturnsTokenAndLocksRowUntilTxEnds(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	tok, _ := issueResetToken(t, u.ID(), time.Now())
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, tok)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByTokenHashForUpdate(ctx, tok.TokenHash())
		if err != nil {
			t.Fatalf("find for update: %v", err)
		}
		assertSameResetToken(t, got, tok)

		err = lockOutsideTx("SELECT id FROM password_reset_tokens WHERE id = $1 FOR UPDATE NOWAIT", tok.ID())
		if !isLockNotAvailable(err) {
			t.Errorf("expected the token row to be locked, got %v", err)
		}
	})
}

func TestPasswordResetTokenRepository_FindByTokenHashForUpdate_ReturnsExpiredToken(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	tok, _ := issueResetToken(t, u.ID(), time.Now().Add(-time.Hour))
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, tok)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByTokenHashForUpdate(ctx, tok.TokenHash())
		if err != nil {
			t.Fatalf("find for update: %v", err)
		}
		if !got.IsExpired(time.Now()) {
			t.Error("expected the restored token to be expired")
		}
	})
}

func TestPasswordResetTokenRepository_FindByTokenHashForUpdate_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)

	runInTestTx(t, func(ctx context.Context) {
		_, err := repo.FindByTokenHashForUpdate(ctx, passwordresettoken.NewToken("missing").Hash())
		if !errors.Is(err, passwordresettoken.ErrPasswordResetTokenNotFound) {
			t.Errorf("expected ErrPasswordResetTokenNotFound, got %v", err)
		}
	})
}

func TestPasswordResetTokenRepository_FindByTokenHashForUpdate_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	tok, _ := issueResetToken(t, u.ID(), time.Now())
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, tok)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	if _, err := repo.FindByTokenHashForUpdate(context.Background(), tok.TokenHash()); err == nil {
		t.Error("expected an error outside a transaction")
	}
}

func TestPasswordResetTokenRepository_DeleteByUserID_DeletesOnlyThatUsersToken(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	target := createResetTokenTestUser(t)
	other := createResetTokenTestUser(t)
	for _, userID := range []uuid.UUID{target.ID(), other.ID()} {
		tok, _ := issueResetToken(t, userID, time.Now())
		if err := runTx(func(ctx context.Context) error {
			return repo.Create(ctx, tok)
		}); err != nil {
			t.Fatalf("create: %v", err)
		}
	}

	// Committed (unlike runInTestTx) so the counts below see the deletion.
	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.DeleteByUserID(ctx, target.ID())
	})
	if err != nil {
		t.Fatalf("delete by user: %v", err)
	}

	if n := countResetTokens(t, "user_id = $1", target.ID()); n != 0 {
		t.Errorf("expected target user's token deleted, %d remain", n)
	}
	if n := countResetTokens(t, "user_id = $1", other.ID()); n != 1 {
		t.Errorf("expected other user's token kept, got %d", n)
	}
}

func TestPasswordResetTokenRepository_DeleteByUserID_NoTokens_Succeeds(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)

	runInTestTx(t, func(ctx context.Context) {
		if err := repo.DeleteByUserID(ctx, uuid.New()); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})
}

func TestPasswordResetTokenRepository_DeleteByUserID_OutsideTx_ReturnsErrorAndKeepsToken(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	tok, _ := issueResetToken(t, u.ID(), time.Now())
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, tok)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := repo.DeleteByUserID(context.Background(), u.ID()); err == nil {
		t.Error("expected an error outside a transaction")
	}
	if n := countResetTokens(t, "id = $1", tok.ID()); n != 1 {
		t.Errorf("expected the token kept, got %d rows", n)
	}
}

func TestPasswordResetTokenRepository_Create_SecondTokenForSameUser_RejectedByUniqueConstraint(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	first, _ := issueResetToken(t, u.ID(), time.Now())
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, first)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	second, _ := issueResetToken(t, u.ID(), time.Now())
	err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, second)
	})
	assertUniqueViolation(t, err, "idx_password_reset_tokens_user_id")
}

func TestPasswordResetTokenTable_ExpiresAtNotAfterCreatedAt_RejectedByCheckConstraint(t *testing.T) {
	setupTest(t)
	u := createResetTokenTestUser(t)
	now := time.Now()

	for _, expiresAt := range []time.Time{now, now.Add(-time.Second)} {
		_, err := testPool.Exec(context.Background(),
			`INSERT INTO password_reset_tokens (user_id, token_hash, expires_at, created_at)
			 VALUES ($1, $2, $3, $4)`,
			u.ID(), uuid.NewString(), expiresAt, now)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("expires_at %v: expected check violation, got %v", expiresAt.Sub(now), err)
		}
	}
}

func TestPasswordResetTokenRepository_Delete_DeletesOnlyThatToken(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	target, _ := issueResetToken(t, createResetTokenTestUser(t).ID(), time.Now())
	kept, _ := issueResetToken(t, createResetTokenTestUser(t).ID(), time.Now())
	for _, tok := range []passwordresettoken.PasswordResetToken{target, kept} {
		if err := runTx(func(ctx context.Context) error {
			return repo.Create(ctx, tok)
		}); err != nil {
			t.Fatalf("create: %v", err)
		}
	}

	if err := runTx(func(ctx context.Context) error {
		return repo.Delete(ctx, target.ID())
	}); err != nil {
		t.Fatalf("delete: %v", err)
	}

	_, err := repo.FindByTokenHash(context.Background(), target.TokenHash())
	if !errors.Is(err, passwordresettoken.ErrPasswordResetTokenNotFound) {
		t.Errorf("expected deleted token to be gone, got %v", err)
	}
	if _, err := repo.FindByTokenHash(context.Background(), kept.TokenHash()); err != nil {
		t.Errorf("expected other token kept, got %v", err)
	}
}

func TestPasswordResetTokenRepository_DeletingUser_CascadesToTokens(t *testing.T) {
	setupTest(t)
	repo := repository.NewPasswordResetTokenRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	tok, _ := issueResetToken(t, u.ID(), time.Now())
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, tok)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}

	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID()); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	if n := countResetTokens(t, "id = $1", tok.ID()); n != 0 {
		t.Errorf("expected token deleted with its user, %d remain", n)
	}
}

func TestPasswordResetTokenTable_HasUniqueUserIDIndex(t *testing.T) {
	setupTest(t)
	var n int
	err := testPool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM pg_indexes
		 WHERE tablename = 'password_reset_tokens'
		   AND indexname = 'idx_password_reset_tokens_user_id'
		   AND indexdef LIKE 'CREATE UNIQUE INDEX %(user_id)'`).Scan(&n)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if n != 1 {
		t.Errorf("expected unique idx_password_reset_tokens_user_id on (user_id), found %d", n)
	}
}
