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
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

const (
	testNewEmail                        = "new-address@example.com"
	emailChangeRequestsMigrationVersion = 18
)

func createEmailChangeTestUser(t *testing.T) user.User {
	t.Helper()
	return createLockTestUser(t, repository.NewUserRepository(testPool, testTracerProvider))
}

// issueEmailChangeRequest truncates timestamps to microseconds, the precision
// of TIMESTAMPTZ, so restored values compare equal.
func issueEmailChangeRequest(t *testing.T, userID uuid.UUID, now time.Time) emailchangerequest.EmailChangeRequest {
	t.Helper()
	req, _, err := emailchangerequest.Issue(userID, testNewEmail, now.Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("issue request: %v", err)
	}
	return req
}

func createEmailChangeRequest(
	t *testing.T, repo emailchangerequest.Repository, userID uuid.UUID, now time.Time,
) emailchangerequest.EmailChangeRequest {
	t.Helper()
	req := issueEmailChangeRequest(t, userID, now)
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, req)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	return req
}

func countEmailChangeRequests(t *testing.T, where string, args ...any) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM email_change_requests WHERE "+where, args...).Scan(&n); err != nil {
		t.Fatalf("count requests: %v", err)
	}
	return n
}

func assertSameEmailChangeRequest(t *testing.T, got, want emailchangerequest.EmailChangeRequest) {
	t.Helper()
	if got.ID() != want.ID() || got.UserID() != want.UserID() || got.TokenHash() != want.TokenHash() ||
		got.NewEmail() != want.NewEmail() ||
		!got.ExpiresAt().Equal(want.ExpiresAt()) || !got.CreatedAt().Equal(want.CreatedAt()) {
		t.Errorf("request mismatch: got {%v %v %v %v %v}, want {%v %v %v %v %v}",
			got.ID(), got.UserID(), got.NewEmail(), got.ExpiresAt(), got.CreatedAt(),
			want.ID(), want.UserID(), want.NewEmail(), want.ExpiresAt(), want.CreatedAt())
	}
}

func TestEmailChangeRequestRepository_Create_ThenFindByTokenHash_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	req := createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(), time.Now())

	got, err := repo.FindByTokenHash(context.Background(), req.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertSameEmailChangeRequest(t, got, req)
}

func TestEmailChangeRequestRepository_Create_DuplicateTokenHash_RejectedByUniqueConstraint(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	req := createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(), time.Now())

	// Another user, so that only the token_hash constraint can reject it.
	dup, err := emailchangerequest.Restore(emailchangerequest.RestoreParams{
		ID: uuid.New(), UserID: createEmailChangeTestUser(t).ID(), TokenHash: req.TokenHash(),
		NewEmail: req.NewEmail(), ExpiresAt: req.ExpiresAt(), CreatedAt: req.CreatedAt(),
	})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	err = runTx(func(ctx context.Context) error {
		return repo.Create(ctx, dup)
	})
	assertUniqueViolation(t, err, "email_change_requests_token_hash_key")
}

func TestEmailChangeRequestRepository_Create_SecondRequestForSameUser_RejectedByUniqueIndex(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	u := createEmailChangeTestUser(t)
	createEmailChangeRequest(t, repo, u.ID(), time.Now())

	err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, issueEmailChangeRequest(t, u.ID(), time.Now()))
	})
	assertUniqueViolation(t, err, "idx_email_change_requests_user_id")
}

func TestEmailChangeRequestRepository_Create_SameNewEmailForAnotherUser_Succeeds(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(), time.Now())

	req := issueEmailChangeRequest(t, createEmailChangeTestUser(t).ID(), time.Now())
	if err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, req)
	}); err != nil {
		t.Errorf("expected two users to be able to request the same address, got %v", err)
	}
}

func TestEmailChangeRequestRepository_DeleteByUserIDThenCreate_ReplacesExistingRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	u := createEmailChangeTestUser(t)
	old := createEmailChangeRequest(t, repo, u.ID(), time.Now())
	replacement := issueEmailChangeRequest(t, u.ID(), time.Now())

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		if err := repo.DeleteByUserID(ctx, u.ID()); err != nil {
			return err
		}
		return repo.Create(ctx, replacement)
	})
	if err != nil {
		t.Fatalf("replace: %v", err)
	}

	_, err = repo.FindByTokenHash(context.Background(), old.TokenHash())
	if !errors.Is(err, emailchangerequest.ErrEmailChangeRequestNotFound) {
		t.Errorf("expected the old request to be gone, got %v", err)
	}
	got, err := repo.FindByTokenHash(context.Background(), replacement.TokenHash())
	if err != nil {
		t.Fatalf("find replacement: %v", err)
	}
	assertSameEmailChangeRequest(t, got, replacement)
}

func TestEmailChangeRequestRepository_FindByTokenHash_ReturnsExpiredRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	req := createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(),
		time.Now().Add(-emailchangerequest.ExpiryDuration-time.Minute))

	got, err := repo.FindByTokenHash(context.Background(), req.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if !got.IsExpired(time.Now()) {
		t.Error("expected the restored request to be expired")
	}
}

func TestEmailChangeRequestRepository_FindByTokenHash_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)

	_, err := repo.FindByTokenHash(context.Background(), emailchangerequest.NewToken("missing").Hash())
	if !errors.Is(err, emailchangerequest.ErrEmailChangeRequestNotFound) {
		t.Errorf("expected ErrEmailChangeRequestNotFound, got %v", err)
	}
}

func TestEmailChangeRequestRepository_FindByTokenHash_CorruptStoredEmail_ReturnsNonDomainError(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	req := createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(), time.Now())
	const corrupt = "not-an-address"
	if _, err := testPool.Exec(context.Background(),
		"UPDATE email_change_requests SET new_email = $2 WHERE id = $1", req.ID(), corrupt); err != nil {
		t.Fatalf("corrupt new_email: %v", err)
	}

	_, err := repo.FindByTokenHash(context.Background(), req.TokenHash())
	if err == nil {
		t.Fatal("expected an error for a corrupt stored address")
	}
	if _, ok := errors.AsType[*domain.DomainError](err); ok {
		t.Errorf("expected a non-domain error, which handlers answer with 500, got %v", err)
	}
	if strings.Contains(err.Error(), corrupt) {
		t.Errorf("expected the error to omit the stored address, got %v", err)
	}
}

func TestEmailChangeRequestRepository_FindByTokenHashForUpdate_ReturnsRequestAndLocksRowUntilTxEnds(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	req := createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(), time.Now())
	const lockQuery = "SELECT id FROM email_change_requests WHERE id = $1 FOR UPDATE NOWAIT"

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByTokenHashForUpdate(ctx, req.TokenHash())
		if err != nil {
			t.Fatalf("find for update: %v", err)
		}
		assertSameEmailChangeRequest(t, got, req)

		if err := lockOutsideTx(lockQuery, req.ID()); !isLockNotAvailable(err) {
			t.Errorf("expected the request row to be locked, got %v", err)
		}
	})

	if err := lockOutsideTx(lockQuery, req.ID()); err != nil {
		t.Errorf("expected the lock to be released after the transaction, got %v", err)
	}
}

func TestEmailChangeRequestRepository_FindByTokenHashForUpdate_ReturnsExpiredRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	req := createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(),
		time.Now().Add(-emailchangerequest.ExpiryDuration-time.Minute))

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByTokenHashForUpdate(ctx, req.TokenHash())
		if err != nil {
			t.Fatalf("find for update: %v", err)
		}
		if !got.IsExpired(time.Now()) {
			t.Error("expected the restored request to be expired")
		}
	})
}

func TestEmailChangeRequestRepository_FindByTokenHashForUpdate_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)

	runInTestTx(t, func(ctx context.Context) {
		_, err := repo.FindByTokenHashForUpdate(ctx, emailchangerequest.NewToken("missing").Hash())
		if !errors.Is(err, emailchangerequest.ErrEmailChangeRequestNotFound) {
			t.Errorf("expected ErrEmailChangeRequestNotFound, got %v", err)
		}
	})
}

func TestEmailChangeRequestRepository_FindByTokenHashForUpdate_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	req := createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(), time.Now())

	if _, err := repo.FindByTokenHashForUpdate(context.Background(), req.TokenHash()); err == nil {
		t.Error("expected an error outside a transaction")
	}
}

func TestEmailChangeRequestRepository_DeleteByUserID_DeletesOnlyThatUsersRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	target := createEmailChangeTestUser(t)
	other := createEmailChangeTestUser(t)
	createEmailChangeRequest(t, repo, target.ID(), time.Now())
	createEmailChangeRequest(t, repo, other.ID(), time.Now())

	// Committed (unlike runInTestTx) so the counts below see the deletion.
	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.DeleteByUserID(ctx, target.ID())
	})
	if err != nil {
		t.Fatalf("delete by user: %v", err)
	}

	if n := countEmailChangeRequests(t, "user_id = $1", target.ID()); n != 0 {
		t.Errorf("expected target user's request deleted, %d remain", n)
	}
	if n := countEmailChangeRequests(t, "user_id = $1", other.ID()); n != 1 {
		t.Errorf("expected other user's request kept, got %d", n)
	}
}

func TestEmailChangeRequestRepository_DeleteByUserID_NoRequest_Succeeds(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)

	runInTestTx(t, func(ctx context.Context) {
		if err := repo.DeleteByUserID(ctx, uuid.New()); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})
}

func TestEmailChangeRequestRepository_DeleteByUserID_OutsideTx_ReturnsErrorAndKeepsRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	u := createEmailChangeTestUser(t)
	req := createEmailChangeRequest(t, repo, u.ID(), time.Now())

	if err := repo.DeleteByUserID(context.Background(), u.ID()); err == nil {
		t.Error("expected an error outside a transaction")
	}
	if n := countEmailChangeRequests(t, "id = $1", req.ID()); n != 1 {
		t.Errorf("expected the request kept, got %d rows", n)
	}
}

func TestEmailChangeRequestRepository_Delete_DeletesOnlyThatRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	target := createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(), time.Now())
	kept := createEmailChangeRequest(t, repo, createEmailChangeTestUser(t).ID(), time.Now())

	if err := runTx(func(ctx context.Context) error {
		return repo.Delete(ctx, target.ID())
	}); err != nil {
		t.Fatalf("delete: %v", err)
	}

	if n := countEmailChangeRequests(t, "id = $1", target.ID()); n != 0 {
		t.Errorf("expected target request deleted, %d remain", n)
	}
	if n := countEmailChangeRequests(t, "id = $1", kept.ID()); n != 1 {
		t.Errorf("expected other request kept, got %d", n)
	}
}

func TestEmailChangeRequestRepository_DeletingUser_CascadesToRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewEmailChangeRequestRepository(testPool, testTracerProvider)
	u := createEmailChangeTestUser(t)
	req := createEmailChangeRequest(t, repo, u.ID(), time.Now())

	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID()); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	if n := countEmailChangeRequests(t, "id = $1", req.ID()); n != 0 {
		t.Errorf("expected request deleted with its user, %d remain", n)
	}
}

func TestEmailChangeRequestsTable_ExpiresAtNotAfterCreatedAt_RejectedByCheckConstraint(t *testing.T) {
	setupTest(t)
	u := createEmailChangeTestUser(t)
	now := time.Now()

	for _, expiresAt := range []time.Time{now, now.Add(-time.Second)} {
		_, err := testPool.Exec(context.Background(),
			`INSERT INTO email_change_requests (user_id, token_hash, new_email, expires_at, created_at)
			 VALUES ($1, $2, $3, $4, $5)`,
			u.ID(), uuid.NewString(), testNewEmail, expiresAt, now)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("expires_at %v from created_at: expected check violation, got %v", expiresAt.Sub(now), err)
		}
	}
}

func TestEmailChangeRequestsMigration_DownDropsTable(t *testing.T) {
	setupTest(t)
	const table = "email_change_requests"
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
		if !tableExists(t, table) {
			t.Errorf("expected migrate up to recreate %s", table)
		}
	})
	if !tableExists(t, table) {
		t.Fatalf("expected %s to exist before down", table)
	}

	if err := mg.Migrate(emailChangeRequestsMigrationVersion - 1); err != nil {
		t.Fatalf("migrate down: %v", err)
	}

	if tableExists(t, table) {
		t.Errorf("expected %s to be dropped after down", table)
	}
}
