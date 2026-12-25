//go:build integration

package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func newTwoFactorChallengeRepo() twofactorchallenge.Repository {
	return repository.NewTwoFactorChallengeRepository(testPool, testTracerProvider)
}

// issueChallenge truncates the time to microseconds, the precision of
// TIMESTAMPTZ, so restored values compare equal.
func issueChallenge(
	t *testing.T,
	userID uuid.UUID,
	now time.Time,
) (twofactorchallenge.TwoFactorChallenge, twofactorchallenge.Token) {
	t.Helper()
	c, token, err := twofactorchallenge.Issue(userID, now.Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("issue challenge: %v", err)
	}
	return c, token
}

func createChallenge(
	t *testing.T,
	repo twofactorchallenge.Repository,
	userID uuid.UUID,
	now time.Time,
) twofactorchallenge.TwoFactorChallenge {
	t.Helper()
	c, _ := issueChallenge(t, userID, now)
	inTx(t, func(ctx context.Context) error { return repo.Create(ctx, c) })
	return c
}

func countChallenges(t *testing.T, where string, arg any) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM two_factor_challenges WHERE "+where, arg).Scan(&n); err != nil {
		t.Fatalf("count two_factor_challenges: %v", err)
	}
	return n
}

func countChallengesByTokenHash(t *testing.T, h twofactorchallenge.TokenHash) int {
	t.Helper()
	return countChallenges(t, "token_hash = $1", h.String())
}

func countChallengesByUserID(t *testing.T, userID uuid.UUID) int {
	t.Helper()
	return countChallenges(t, "user_id = $1", userID)
}

func assertSameChallenge(t *testing.T, got, want twofactorchallenge.TwoFactorChallenge) {
	t.Helper()
	if got.TokenHash() != want.TokenHash() {
		t.Error("TokenHash differs")
	}
	if got.UserID() != want.UserID() {
		t.Errorf("UserID = %v, want %v", got.UserID(), want.UserID())
	}
	if !got.ExpiresAt().Equal(want.ExpiresAt()) {
		t.Errorf("ExpiresAt = %v, want %v", got.ExpiresAt(), want.ExpiresAt())
	}
	if !got.CreatedAt().Equal(want.CreatedAt()) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt(), want.CreatedAt())
	}
}

func TestTwoFactorChallengeRepository_Create_ThenFind_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	want := createChallenge(t, repo, createTwoFactorTestUserID(t), time.Now())

	got, err := repo.FindByTokenHash(context.Background(), want.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertSameChallenge(t, got, want)
	locked := inTxValue(t, func(ctx context.Context) (twofactorchallenge.TwoFactorChallenge, error) {
		return repo.FindByTokenHashForUpdate(ctx, want.TokenHash())
	})
	assertSameChallenge(t, locked, want)
}

func TestTwoFactorChallengeRepository_Create_StoresOnlyTheHash(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	userID := createTwoFactorTestUserID(t)
	c, token := issueChallenge(t, userID, time.Now())
	inTx(t, func(ctx context.Context) error { return repo.Create(ctx, c) })

	if n := countChallenges(t, "token_hash = $1", token.String()); n != 0 {
		t.Errorf("rows keyed by the plaintext token = %d, want 0", n)
	}
	if n := countChallengesByTokenHash(t, token.Hash()); n != 1 {
		t.Errorf("rows keyed by the token hash = %d, want 1", n)
	}
}

// Signing in on several devices at once must not cancel each other
// (SPEC-016).
func TestTwoFactorChallengeRepository_Create_KeepsUsersOtherChallenges(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	userID := createTwoFactorTestUserID(t)
	first := createChallenge(t, repo, userID, time.Now())
	second := createChallenge(t, repo, userID, time.Now())

	if n := countChallengesByTokenHash(t, first.TokenHash()); n != 1 {
		t.Errorf("first challenge rows = %d, want 1", n)
	}
	if n := countChallengesByTokenHash(t, second.TokenHash()); n != 1 {
		t.Errorf("second challenge rows = %d, want 1", n)
	}
}

func TestTwoFactorChallengeRepository_Create_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	c, _ := issueChallenge(t, createTwoFactorTestUserID(t), time.Now())

	if err := repo.Create(context.Background(), c); err == nil {
		t.Error("expected an error outside a transaction")
	}
	if n := countChallengesByTokenHash(t, c.TokenHash()); n != 0 {
		t.Errorf("rows stored outside a transaction = %d, want 0", n)
	}
}

func TestTwoFactorChallengeRepository_Find_ReturnsExpiredChallenge(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	c := createChallenge(t, repo, createTwoFactorTestUserID(t), time.Now().Add(-time.Hour))

	got, err := repo.FindByTokenHash(context.Background(), c.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if !got.IsExpired(time.Now()) {
		t.Error("FindByTokenHash: expected the restored challenge to be expired")
	}
	locked := inTxValue(t, func(ctx context.Context) (twofactorchallenge.TwoFactorChallenge, error) {
		return repo.FindByTokenHashForUpdate(ctx, c.TokenHash())
	})
	if !locked.IsExpired(time.Now()) {
		t.Error("FindByTokenHashForUpdate: expected the restored challenge to be expired")
	}
}

func TestTwoFactorChallengeRepository_Find_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	missing := twofactorchallenge.NewToken("missing").Hash()

	_, err := repo.FindByTokenHash(context.Background(), missing)
	if !errors.Is(err, twofactorchallenge.ErrTwoFactorChallengeNotFound) {
		t.Errorf("FindByTokenHash error = %v, want ErrTwoFactorChallengeNotFound", err)
	}
	_, err = runTxValue(func(ctx context.Context) (twofactorchallenge.TwoFactorChallenge, error) {
		return repo.FindByTokenHashForUpdate(ctx, missing)
	})
	if !errors.Is(err, twofactorchallenge.ErrTwoFactorChallengeNotFound) {
		t.Errorf("FindByTokenHashForUpdate error = %v, want ErrTwoFactorChallengeNotFound", err)
	}
}

func TestTwoFactorChallengeRepository_FindByTokenHash_DoesNotLockRow(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	c := createChallenge(t, repo, createTwoFactorTestUserID(t), time.Now())

	runInTestTx(t, func(ctx context.Context) {
		if _, err := repo.FindByTokenHash(ctx, c.TokenHash()); err != nil {
			t.Fatalf("find: %v", err)
		}
		if err := lockOutsideTx(
			"SELECT token_hash FROM two_factor_challenges WHERE token_hash = $1 FOR UPDATE NOWAIT",
			c.TokenHash().String()); err != nil {
			t.Errorf("expected the challenge row to be unlocked, got %v", err)
		}
	})
}

func TestTwoFactorChallengeRepository_FindByTokenHashForUpdate_LocksRowUntilTxEnds(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	c := createChallenge(t, repo, createTwoFactorTestUserID(t), time.Now())

	runInTestTx(t, func(ctx context.Context) {
		if _, err := repo.FindByTokenHashForUpdate(ctx, c.TokenHash()); err != nil {
			t.Fatalf("find for update: %v", err)
		}
		err := lockOutsideTx(
			"SELECT token_hash FROM two_factor_challenges WHERE token_hash = $1 FOR UPDATE NOWAIT",
			c.TokenHash().String())
		if !isLockNotAvailable(err) {
			t.Errorf("expected the challenge row to be locked, got %v", err)
		}
	})
}

func TestTwoFactorChallengeRepository_FindByTokenHashForUpdate_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	c := createChallenge(t, repo, createTwoFactorTestUserID(t), time.Now())

	if _, err := repo.FindByTokenHashForUpdate(context.Background(), c.TokenHash()); err == nil {
		t.Error("expected an error outside a transaction")
	}
}

func TestTwoFactorChallengeRepository_Delete_DeletesOnlyThatChallenge(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	userID := createTwoFactorTestUserID(t)
	target := createChallenge(t, repo, userID, time.Now())
	kept := createChallenge(t, repo, userID, time.Now())

	inTx(t, func(ctx context.Context) error { return repo.Delete(ctx, target.TokenHash()) })

	if n := countChallengesByTokenHash(t, target.TokenHash()); n != 0 {
		t.Errorf("deleted challenge rows = %d, want 0", n)
	}
	if n := countChallengesByTokenHash(t, kept.TokenHash()); n != 1 {
		t.Errorf("other challenge rows = %d, want 1", n)
	}
}

func TestTwoFactorChallengeRepository_Delete_NoMatch_Succeeds(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()

	inTx(t, func(ctx context.Context) error {
		return repo.Delete(ctx, twofactorchallenge.NewToken("missing").Hash())
	})
}

func TestTwoFactorChallengeRepository_Delete_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	c := createChallenge(t, repo, createTwoFactorTestUserID(t), time.Now())

	if err := repo.Delete(context.Background(), c.TokenHash()); err == nil {
		t.Error("expected an error outside a transaction")
	}
	if n := countChallengesByTokenHash(t, c.TokenHash()); n != 1 {
		t.Errorf("rows after a delete outside a transaction = %d, want 1", n)
	}
}

func TestTwoFactorChallengeRepository_DeleteByUserID_DeletesEveryChallengeOfOnlyThatUser(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	userID := createTwoFactorTestUserID(t)
	otherUserID := createTwoFactorTestUserID(t)
	createChallenge(t, repo, userID, time.Now())
	createChallenge(t, repo, userID, time.Now())
	createChallenge(t, repo, otherUserID, time.Now())
	if n := countChallengesByUserID(t, userID); n != 2 {
		t.Fatalf("challenges of the user before delete = %d, want 2", n)
	}

	inTx(t, func(ctx context.Context) error { return repo.DeleteByUserID(ctx, userID) })

	if n := countChallengesByUserID(t, userID); n != 0 {
		t.Errorf("challenges of the user after delete = %d, want 0", n)
	}
	if n := countChallengesByUserID(t, otherUserID); n != 1 {
		t.Errorf("challenges of the other user after delete = %d, want 1", n)
	}
}

func TestTwoFactorChallengeRepository_DeleteByUserID_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	userID := createTwoFactorTestUserID(t)
	createChallenge(t, repo, userID, time.Now())

	if err := repo.DeleteByUserID(context.Background(), userID); err == nil {
		t.Error("expected an error outside a transaction")
	}
	if n := countChallengesByUserID(t, userID); n != 1 {
		t.Errorf("challenges after a delete outside a transaction = %d, want 1", n)
	}
}

func TestTwoFactorChallengeRepository_DeletingUser_CascadesToChallenges(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorChallengeRepo()
	userID := createTwoFactorTestUserID(t)
	createChallenge(t, repo, userID, time.Now())
	createChallenge(t, repo, userID, time.Now())
	if n := countChallengesByUserID(t, userID); n != 2 {
		t.Fatalf("challenges before delete = %d, want 2", n)
	}

	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	if n := countChallengesByUserID(t, userID); n != 0 {
		t.Errorf("challenges after deleting the user = %d, want 0", n)
	}
}

func TestTwoFactorChallengeTable_ExpiresAtNotAfterCreatedAt_RejectedByCheckConstraint(t *testing.T) {
	setupTest(t)
	userID := createTwoFactorTestUserID(t)
	now := time.Now()

	for _, expiresAt := range []time.Time{now, now.Add(-time.Second)} {
		_, err := testPool.Exec(context.Background(),
			`INSERT INTO two_factor_challenges (token_hash, user_id, expires_at, created_at)
			 VALUES ($1, $2, $3, $4)`,
			uuid.NewString(), userID, expiresAt, now)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("expires_at %v: expected check violation, got %v", expiresAt.Sub(now), err)
		}
	}
}

func TestTwoFactorChallengeTable_HasIndexes(t *testing.T) {
	setupTest(t)
	assertIndexDef(t, "two_factor_challenges", "idx_two_factor_challenges_user_id", "CREATE INDEX %(user_id)")
	assertIndexDef(t, "two_factor_challenges", "idx_two_factor_challenges_expires_at", "CREATE INDEX %(expires_at)")
}
