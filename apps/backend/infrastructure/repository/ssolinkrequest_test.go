//go:build integration

package repository_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

// issueSSOLinkRequest truncates timestamps to microseconds, the precision of
// TIMESTAMPTZ, so restored values compare equal.
func issueSSOLinkRequest(
	t *testing.T, u user.User, provider string, now time.Time,
) (ssolinkrequest.SSOLinkRequest, ssolinkrequest.Token) {
	t.Helper()
	r, token, err := ssolinkrequest.Issue(ssolinkrequest.IssueParams{
		UserID: u.ID(), Provider: provider, Subject: "subject-" + uuid.NewString(), Email: u.Email(),
	}, now.Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("issue sso link request: %v", err)
	}
	return r, token
}

// replaceSSOLinkRequest commits ReplaceForUser so later queries see it.
func replaceSSOLinkRequest(t *testing.T, repo ssolinkrequest.Repository, r ssolinkrequest.SSOLinkRequest) {
	t.Helper()
	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.ReplaceForUser(ctx, r)
	})
	if err != nil {
		t.Fatalf("replace for user: %v", err)
	}
}

func createSSOLinkRequest(
	t *testing.T, repo ssolinkrequest.Repository, u user.User, now time.Time,
) ssolinkrequest.SSOLinkRequest {
	t.Helper()
	r, _ := issueSSOLinkRequest(t, u, "mock", now)
	replaceSSOLinkRequest(t, repo, r)
	return r
}

func countSSOLinkRequestsByTokenHash(t *testing.T, tokenHash string) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM sso_link_requests WHERE token_hash = $1", tokenHash).Scan(&n); err != nil {
		t.Fatalf("count sso link requests: %v", err)
	}
	return n
}

func assertSameSSOLinkRequest(t *testing.T, got, want ssolinkrequest.SSOLinkRequest) {
	t.Helper()
	// The token hash is compared without printing it.
	if got.TokenHash() != want.TokenHash() {
		t.Error("token hash mismatch")
	}
	if got.UserID() != want.UserID() || got.Provider() != want.Provider() || got.Subject() != want.Subject() ||
		got.Email() != want.Email() || !got.ExpiresAt().Equal(want.ExpiresAt()) ||
		!got.CreatedAt().Equal(want.CreatedAt()) {
		t.Errorf("sso link request mismatch: got {%v %v %v %v %v %v}, want {%v %v %v %v %v %v}",
			got.UserID(), got.Provider(), got.Subject(), got.Email(), got.ExpiresAt(), got.CreatedAt(),
			want.UserID(), want.Provider(), want.Subject(), want.Email(), want.ExpiresAt(), want.CreatedAt())
	}
}

func TestSSOLinkRequestRepository_ReplaceForUser_ThenFindByTokenHash_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	want := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())

	got, err := repo.FindByTokenHash(context.Background(), want.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertSameSSOLinkRequest(t, got, want)
}

func TestSSOLinkRequestRepository_ReplaceForUser_StoresOnlyTheHash(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	r, token := issueSSOLinkRequest(t, createResetTokenTestUser(t), "mock", time.Now())

	replaceSSOLinkRequest(t, repo, r)

	if n := countSSOLinkRequestsByTokenHash(t, token.String()); n != 0 {
		t.Errorf("plaintext token must not be stored, found %d rows", n)
	}
	if n := countSSOLinkRequestsByTokenHash(t, r.TokenHash().String()); n != 1 {
		t.Errorf("expected 1 row with the hash, got %d", n)
	}
}

func TestSSOLinkRequestRepository_ReplaceForUser_ReplacesOnlyThatUsersExistingRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	target := createResetTokenTestUser(t)
	old := createSSOLinkRequest(t, repo, target, time.Now())
	other := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())

	replacement := createSSOLinkRequest(t, repo, target, time.Now())

	if n := countSSOLinkRequestsByTokenHash(t, old.TokenHash().String()); n != 0 {
		t.Errorf("expected the user's previous request replaced, %d remain", n)
	}
	if n := countSSOLinkRequestsByTokenHash(t, replacement.TokenHash().String()); n != 1 {
		t.Errorf("expected the replacement stored, got %d", n)
	}
	if n := countSSOLinkRequestsByTokenHash(t, other.TokenHash().String()); n != 1 {
		t.Errorf("expected the other user's request kept, got %d", n)
	}
}

func TestSSOLinkRequestRepository_ReplaceForUser_FailedReplacement_KeepsExisting(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	existing := createSSOLinkRequest(t, repo, u, time.Now())
	other := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())
	// Reusing the other user's token hash makes the replacement fail on the
	// primary key after the user's existing row has been found.
	replacement, err := ssolinkrequest.Restore(ssolinkrequest.RestoreParams{
		TokenHash: other.TokenHash(), UserID: u.ID(), Provider: "mock", Subject: "subject",
		Email: u.Email(), ExpiresAt: existing.ExpiresAt(), CreatedAt: existing.CreatedAt(),
	})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}

	err = runTx(func(ctx context.Context) error {
		return repo.ReplaceForUser(ctx, replacement)
	})

	assertUniqueViolation(t, err, "sso_link_requests_pkey")
	if n := countSSOLinkRequestsByTokenHash(t, existing.TokenHash().String()); n != 1 {
		t.Errorf("expected the existing request kept, got %d rows", n)
	}
}

func TestSSOLinkRequestRepository_ReplaceForUser_UsersRowLocked_DoesNotWaitForIt(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	existing := createSSOLinkRequest(t, repo, u, time.Now())
	replacement, _ := issueSSOLinkRequest(t, u, "mock", time.Now())

	// The link confirmation holds the users row FOR UPDATE and then locks the
	// request row (SPEC-012). Replacing must not wait for the users row while
	// holding the request row, or the two flows deadlock.
	confirmTx, err := testPool.Begin(context.Background())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() {
		if err := confirmTx.Rollback(context.Background()); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Errorf("rollback: %v", err)
		}
	})
	if _, err := confirmTx.Exec(context.Background(),
		"SELECT id FROM users WHERE id = $1 FOR UPDATE", u.ID()); err != nil {
		t.Fatalf("lock users row: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := db.NewPgxTxManager(testPool).RunInTx(ctx, func(ctx context.Context) error {
		return repo.ReplaceForUser(ctx, replacement)
	}); err != nil {
		t.Fatalf("expected the replacement not to wait for the users row lock, got %v", err)
	}

	if err := confirmTx.Rollback(context.Background()); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if n := countSSOLinkRequestsByTokenHash(t, existing.TokenHash().String()); n != 0 {
		t.Errorf("expected the previous request replaced, %d remain", n)
	}
	if n := countSSOLinkRequestsByTokenHash(t, replacement.TokenHash().String()); n != 1 {
		t.Errorf("expected the replacement stored, got %d", n)
	}
}

func TestSSOLinkRequestRepository_ReplaceForUser_UnregisteredProvider_IsStored(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	// The provider column has no CHECK constraint (ADR-019), so a provider
	// added later needs no migration.
	r, _ := issueSSOLinkRequest(t, createResetTokenTestUser(t), "provider-added-later", time.Now())

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.ReplaceForUser(ctx, r)
	})
	if err != nil {
		t.Errorf("expected any provider to be stored, got %v", err)
	}
}

func TestSSOLinkRequestRepository_FindByTokenHash_ReturnsExpiredRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	r := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now().Add(-time.Hour))

	got, err := repo.FindByTokenHash(context.Background(), r.TokenHash())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if !got.IsExpired(time.Now()) {
		t.Error("expected the restored request to be expired")
	}
}

func TestSSOLinkRequestRepository_FindByTokenHash_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)

	_, err := repo.FindByTokenHash(context.Background(), ssolinkrequest.NewToken("missing").Hash())
	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		t.Errorf("expected ErrSSOLinkRequestNotFound, got %v", err)
	}
}

func TestSSOLinkRequestRepository_FindByTokenHashForUpdate_ReturnsRequestAndLocksRowUntilTxEnds(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	want := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByTokenHashForUpdate(ctx, want.TokenHash())
		if err != nil {
			t.Fatalf("find for update: %v", err)
		}
		assertSameSSOLinkRequest(t, got, want)

		err = lockOutsideTx(
			"SELECT token_hash FROM sso_link_requests WHERE token_hash = $1 FOR UPDATE NOWAIT",
			want.TokenHash().String())
		if !isLockNotAvailable(err) {
			t.Errorf("expected the sso link request row to be locked, got %v", err)
		}
	})
}

func TestSSOLinkRequestRepository_FindByTokenHashForUpdate_ReturnsExpiredRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	r := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now().Add(-time.Hour))

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByTokenHashForUpdate(ctx, r.TokenHash())
		if err != nil {
			t.Fatalf("find for update: %v", err)
		}
		if !got.IsExpired(time.Now()) {
			t.Error("expected the restored request to be expired")
		}
	})
}

func TestSSOLinkRequestRepository_FindByTokenHashForUpdate_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)

	runInTestTx(t, func(ctx context.Context) {
		_, err := repo.FindByTokenHashForUpdate(ctx, ssolinkrequest.NewToken("missing").Hash())
		if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
			t.Errorf("expected ErrSSOLinkRequestNotFound, got %v", err)
		}
	})
}

func TestSSOLinkRequestRepository_FindByTokenHashForUpdate_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	r := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())

	if _, err := repo.FindByTokenHashForUpdate(context.Background(), r.TokenHash()); err == nil {
		t.Error("expected an error outside a transaction")
	}
}

func TestSSOLinkRequestRepository_DeleteByTokenHash_DeletesOnlyThatRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	target := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())
	kept := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())

	if err := runTx(func(ctx context.Context) error {
		return repo.DeleteByTokenHash(ctx, target.TokenHash())
	}); err != nil {
		t.Fatalf("delete: %v", err)
	}

	_, err := repo.FindByTokenHash(context.Background(), target.TokenHash())
	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		t.Errorf("expected the deleted request to be gone, got %v", err)
	}
	if _, err := repo.FindByTokenHash(context.Background(), kept.TokenHash()); err != nil {
		t.Errorf("expected the other request kept, got %v", err)
	}
}

func TestSSOLinkRequestRepository_DeleteByTokenHash_NoMatch_Succeeds(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)

	if err := runTx(func(ctx context.Context) error {
		return repo.DeleteByTokenHash(ctx, ssolinkrequest.NewToken("missing").Hash())
	}); err != nil {
		t.Errorf("expected deleting a missing request to succeed, got %v", err)
	}
}

func TestSSOLinkRequestRepository_DeletingUser_CascadesToRequests(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	r := createSSOLinkRequest(t, repo, u, time.Now())

	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID()); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	if n := countSSOLinkRequestsByTokenHash(t, r.TokenHash().String()); n != 0 {
		t.Errorf("expected the request deleted with its user, %d remain", n)
	}
}

func TestSSOLinkRequestTable_SecondRequestForSameUser_RejectedByUniqueIndex(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	createSSOLinkRequest(t, repo, u, time.Now())
	now := time.Now()

	_, err := testPool.Exec(context.Background(),
		`INSERT INTO sso_link_requests (token_hash, user_id, provider, subject, email, expires_at, created_at)
		 VALUES ('another-hash', $1, 'mock', 'subject', $2, $3, $4)`,
		u.ID(), string(u.Email()), now.Add(time.Minute), now)
	assertUniqueViolation(t, err, "idx_sso_link_requests_user_id")
}

func TestSSOLinkRequestTable_ExpiresAtNotAfterCreatedAt_RejectedByCheckConstraint(t *testing.T) {
	setupTest(t)
	now := time.Now()

	for _, expiresAt := range []time.Time{now, now.Add(-time.Second)} {
		// A fresh user per row, so that only the check constraint can reject it.
		u := createResetTokenTestUser(t)
		_, err := testPool.Exec(context.Background(),
			`INSERT INTO sso_link_requests (token_hash, user_id, provider, subject, email, expires_at, created_at)
			 VALUES ($1, $2, 'mock', 'subject', $3, $4, $5)`,
			uuid.NewString(), u.ID(), string(u.Email()), expiresAt, now)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("expires_at %v: expected check violation, got %v", expiresAt.Sub(now), err)
		}
	}
}

func TestSSOLinkRequestTable_HasIndexes(t *testing.T) {
	setupTest(t)
	assertIndexDef(t, "sso_link_requests", "idx_sso_link_requests_user_id", "CREATE UNIQUE INDEX %(user_id)")
	assertIndexDef(t, "sso_link_requests", "idx_sso_link_requests_expires_at", "CREATE INDEX %(expires_at)")
}

func TestSSOLinkRequestRepository_FindByTokenHash_InvalidStoredEmail_ReturnsPlainErrorWithoutEmail(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)
	const storedEmail = "not-an-email"
	tokenHash := ssolinkrequest.NewToken("token").Hash()
	now := time.Now()
	_, err := testPool.Exec(context.Background(),
		`INSERT INTO sso_link_requests (token_hash, user_id, provider, subject, email, expires_at, created_at)
		 VALUES ($1, $2, 'mock', 'subject', $3, $4, $5)`,
		tokenHash.String(), u.ID(), storedEmail, now.Add(time.Minute), now)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	_, err = repo.FindByTokenHash(context.Background(), tokenHash)

	if err == nil {
		t.Fatal("expected an error for an invalid stored email")
	}
	// Errors are logged by callers, so the email must not appear in them
	// (data-handling-guidelines).
	if strings.Contains(err.Error(), storedEmail) {
		t.Errorf("error must not contain the stored email: %v", err)
	}
	// Corrupt stored data is a server fault, so it must not carry a domain
	// error code that handlers map to a client error.
	if de, ok := errors.AsType[*domain.DomainError](err); ok {
		t.Errorf("error must not wrap a domain error, got code %s", de.Code())
	}
}

func TestSSOLinkRequestRepository_DeleteByUserID_DeletesOnlyThatUsersRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	target := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())
	kept := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())

	// Committed (unlike runInTestTx) so the counts below see the deletion.
	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.DeleteByUserID(ctx, target.UserID())
	})
	if err != nil {
		t.Fatalf("delete by user: %v", err)
	}

	if n := countSSOLinkRequestsByTokenHash(t, target.TokenHash().String()); n != 0 {
		t.Errorf("expected the target user's request deleted, %d remain", n)
	}
	if n := countSSOLinkRequestsByTokenHash(t, kept.TokenHash().String()); n != 1 {
		t.Errorf("expected the other user's request kept, got %d", n)
	}
}

func TestSSOLinkRequestRepository_DeleteByUserID_NoRequest_Succeeds(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	u := createResetTokenTestUser(t)

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.DeleteByUserID(ctx, u.ID())
	})
	if err != nil {
		t.Errorf("expected deleting a missing request to succeed, got %v", err)
	}
}

func TestSSOLinkRequestRepository_DeleteByUserID_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOLinkRequestRepository(testPool, testTracerProvider)
	r := createSSOLinkRequest(t, repo, createResetTokenTestUser(t), time.Now())

	if err := repo.DeleteByUserID(context.Background(), r.UserID()); err == nil {
		t.Error("expected an error outside a transaction")
	}
	if n := countSSOLinkRequestsByTokenHash(t, r.TokenHash().String()); n != 1 {
		t.Errorf("expected the request kept, got %d", n)
	}
}
