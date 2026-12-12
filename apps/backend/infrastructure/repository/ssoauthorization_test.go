//go:build integration

package repository_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

// testCodeVerifier satisfies the RFC 7636 syntax that Issue checks.
var testCodeVerifier = strings.Repeat("a", 43)

// issueSSOAuthorization truncates timestamps to microseconds, the precision of
// TIMESTAMPTZ, so restored values compare equal.
func issueSSOAuthorization(
	t *testing.T, provider string, now time.Time,
) (ssoauthorization.SSOAuthorization, ssoauthorization.State) {
	t.Helper()
	a, state, err := ssoauthorization.Issue(provider, testCodeVerifier, now.Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("issue sso authorization: %v", err)
	}
	return a, state
}

func createSSOAuthorization(
	t *testing.T, repo ssoauthorization.Repository, now time.Time,
) ssoauthorization.SSOAuthorization {
	t.Helper()
	a, _ := issueSSOAuthorization(t, "mock", now)
	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, a)
	})
	return a
}

func countSSOAuthorizationsByStateHash(t *testing.T, stateHash string) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM sso_authorizations WHERE state_hash = $1", stateHash).Scan(&n); err != nil {
		t.Fatalf("count sso authorizations: %v", err)
	}
	return n
}

func assertSameSSOAuthorization(t *testing.T, got, want ssoauthorization.SSOAuthorization) {
	t.Helper()
	// The secret fields are compared without printing them.
	if got.StateHash() != want.StateHash() || got.CodeVerifier() != want.CodeVerifier() || got.Nonce() != want.Nonce() {
		t.Error("state hash, code_verifier or nonce mismatch")
	}
	if got.Provider() != want.Provider() || !got.ExpiresAt().Equal(want.ExpiresAt()) ||
		!got.CreatedAt().Equal(want.CreatedAt()) {
		t.Errorf("sso authorization mismatch: got {%v %v %v}, want {%v %v %v}",
			got.Provider(), got.ExpiresAt(), got.CreatedAt(),
			want.Provider(), want.ExpiresAt(), want.CreatedAt())
	}
	gotUserID, gotOK := got.UserID()
	wantUserID, wantOK := want.UserID()
	if got.Purpose() != want.Purpose() || gotUserID != wantUserID || gotOK != wantOK {
		t.Errorf("purpose and user id = {%v %v %v}, want {%v %v %v}",
			got.Purpose(), gotUserID, gotOK, want.Purpose(), wantUserID, wantOK)
	}
}

func createReauthSSOAuthorization(
	t *testing.T, repo ssoauthorization.Repository, userID uuid.UUID,
) ssoauthorization.SSOAuthorization {
	t.Helper()
	a, _, err := ssoauthorization.IssueForReauth(
		"mock", testCodeVerifier, userID, time.Now().Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("issue reauth sso authorization: %v", err)
	}
	if err := repo.Create(context.Background(), a); err != nil {
		t.Fatalf("create: %v", err)
	}
	return a
}

func TestSSOAuthorizationRepository_Create_ThenFindByStateHashForUpdate_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	want := createSSOAuthorization(t, repo, time.Now())

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByStateHashForUpdate(ctx, want.StateHash())
		if err != nil {
			t.Fatalf("find for update: %v", err)
		}
		assertSameSSOAuthorization(t, got, want)
	})
}

func TestSSOAuthorizationRepository_Create_ReauthRequest_RestoresPurposeAndUserID(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	want := createReauthSSOAuthorization(t, repo, createTestUser(t).ID())

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByStateHashForUpdate(ctx, want.StateHash())
		if err != nil {
			t.Fatalf("find for update: %v", err)
		}
		assertSameSSOAuthorization(t, got, want)
	})
}

func TestSSOAuthorizationTable_DeletingUser_DeletesOnlyTheirReauthRequests(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	target, other := createTestUser(t), createTestUser(t)
	deleted := createReauthSSOAuthorization(t, repo, target.ID())
	keptReauth := createReauthSSOAuthorization(t, repo, other.ID())
	keptLogin := createSSOAuthorization(t, repo, time.Now())

	if n := countSSOAuthorizationsByStateHash(t, deleted.StateHash().String()); n != 1 {
		t.Fatalf("reauth request rows before deleting the user = %d, want 1", n)
	}
	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", target.ID()); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	if n := countSSOAuthorizationsByStateHash(t, deleted.StateHash().String()); n != 0 {
		t.Errorf("deleted user's reauth request rows = %d, want 0", n)
	}
	for name, a := range map[string]ssoauthorization.SSOAuthorization{
		"other user's reauth": keptReauth, "sign-in": keptLogin,
	} {
		if n := countSSOAuthorizationsByStateHash(t, a.StateHash().String()); n != 1 {
			t.Errorf("%s request rows = %d, want 1", name, n)
		}
	}
}

func insertSSOAuthorizationRow(purpose string, userID *uuid.UUID) error {
	_, err := testPool.Exec(context.Background(),
		`INSERT INTO sso_authorizations (state_hash, provider, code_verifier, nonce, purpose, user_id, expires_at)
		 VALUES ($1, 'mock', $2, 'nonce', $3, $4, NOW() + INTERVAL '10 minutes')`,
		uuid.NewString(), testCodeVerifier, purpose, userID)
	return err
}

func TestSSOAuthorizationTable_PurposeInconsistentWithUserID_RejectedByCheckConstraint(t *testing.T) {
	setupTest(t)
	userID := createTestUser(t).ID()

	tests := []struct {
		purpose string
		userID  *uuid.UUID
	}{
		{"reauth", nil},
		{"login", &userID},
		{"purpose-added-later", &userID},
	}
	for _, tt := range tests {
		err := insertSSOAuthorizationRow(tt.purpose, tt.userID)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("purpose %q, user_id set %v: expected check violation, got %v", tt.purpose, tt.userID != nil, err)
		}
	}
}

func TestSSOAuthorizationTable_UnknownPurpose_IsStored(t *testing.T) {
	setupTest(t)
	// The purpose values are not limited by a CHECK constraint (ADR-019).
	if err := insertSSOAuthorizationRow("purpose-added-later", nil); err != nil {
		t.Errorf("expected any purpose to be stored, got %v", err)
	}
}

func TestSSOAuthorizationRepository_Create_StoresOnlyTheHash(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	a, state := issueSSOAuthorization(t, "mock", time.Now())

	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, a)
	})

	if n := countSSOAuthorizationsByStateHash(t, state.String()); n != 0 {
		t.Errorf("plaintext state must not be stored, found %d rows", n)
	}
	if n := countSSOAuthorizationsByStateHash(t, a.StateHash().String()); n != 1 {
		t.Errorf("expected 1 row with the hash, got %d", n)
	}
}

func TestSSOAuthorizationRepository_Create_DuplicateStateHash_RejectedByPrimaryKey(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	a := createSSOAuthorization(t, repo, time.Now())

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.Create(ctx, a)
	})
	assertUniqueViolation(t, err, "sso_authorizations_pkey")
}

func TestSSOAuthorizationRepository_Create_UnregisteredProvider_IsStored(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	// The provider column has no CHECK constraint (ADR-019), so a provider
	// added later needs no migration.
	a, _ := issueSSOAuthorization(t, "provider-added-later", time.Now())

	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, a)
	})
}

func TestSSOAuthorizationRepository_FindByStateHashForUpdate_LocksRowUntilTxEnds(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	a := createSSOAuthorization(t, repo, time.Now())

	runInTestTx(t, func(ctx context.Context) {
		if _, err := repo.FindByStateHashForUpdate(ctx, a.StateHash()); err != nil {
			t.Fatalf("find for update: %v", err)
		}

		err := lockOutsideTx(
			"SELECT state_hash FROM sso_authorizations WHERE state_hash = $1 FOR UPDATE NOWAIT",
			a.StateHash().String())
		if !isLockNotAvailable(err) {
			t.Errorf("expected the sso authorization row to be locked, got %v", err)
		}
	})
}

func TestSSOAuthorizationRepository_FindByStateHashForUpdate_ReturnsExpiredRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	a := createSSOAuthorization(t, repo, time.Now().Add(-time.Hour))

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByStateHashForUpdate(ctx, a.StateHash())
		if err != nil {
			t.Fatalf("find for update: %v", err)
		}
		if !got.IsExpired(time.Now()) {
			t.Error("expected the restored request to be expired")
		}
	})
}

func TestSSOAuthorizationRepository_FindByStateHashForUpdate_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)

	runInTestTx(t, func(ctx context.Context) {
		_, err := repo.FindByStateHashForUpdate(ctx, ssoauthorization.NewState("missing").Hash())
		if !errors.Is(err, ssoauthorization.ErrSSOAuthorizationNotFound) {
			t.Errorf("expected ErrSSOAuthorizationNotFound, got %v", err)
		}
	})
}

func TestSSOAuthorizationRepository_FindByStateHashForUpdate_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	a := createSSOAuthorization(t, repo, time.Now())

	if _, err := repo.FindByStateHashForUpdate(context.Background(), a.StateHash()); err == nil {
		t.Error("expected an error outside a transaction")
	}
}

func TestSSOAuthorizationRepository_Delete_DeletesOnlyThatRequest(t *testing.T) {
	setupTest(t)
	repo := repository.NewSSOAuthorizationRepository(testPool, testTracerProvider)
	target := createSSOAuthorization(t, repo, time.Now())
	kept := createSSOAuthorization(t, repo, time.Now())

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.Delete(ctx, target.StateHash())
	})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}

	if n := countSSOAuthorizationsByStateHash(t, target.StateHash().String()); n != 0 {
		t.Errorf("expected the used request deleted, %d remain", n)
	}
	if n := countSSOAuthorizationsByStateHash(t, kept.StateHash().String()); n != 1 {
		t.Errorf("expected the other request kept, got %d", n)
	}
}

func TestSSOAuthorizationTable_ExpiresAtNotAfterCreatedAt_RejectedByCheckConstraint(t *testing.T) {
	setupTest(t)
	now := time.Now()

	for i, expiresAt := range []time.Time{now, now.Add(-time.Second)} {
		_, err := testPool.Exec(context.Background(),
			`INSERT INTO sso_authorizations (state_hash, provider, code_verifier, nonce, expires_at, created_at)
			 VALUES ($1, 'mock', $2, 'nonce', $3, $4)`,
			[]string{"hash-equal", "hash-before"}[i], testCodeVerifier, expiresAt, now)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("expires_at %v: expected check violation, got %v", expiresAt.Sub(now), err)
		}
	}
}

func TestSSOAuthorizationTable_HasExpiresAtIndex(t *testing.T) {
	setupTest(t)
	assertIndexDef(t, "sso_authorizations", "idx_sso_authorizations_expires_at", "CREATE INDEX %(expires_at)")
}

// assertIndexDef checks that index exists on table with a definition matching
// the LIKE pattern, so a missing or non-unique index fails.
func assertIndexDef(t *testing.T, table, index, likePattern string) {
	t.Helper()
	var n int
	err := testPool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM pg_indexes
		 WHERE tablename = $1 AND indexname = $2 AND indexdef LIKE $3`,
		table, index, likePattern).Scan(&n)
	if err != nil {
		t.Fatalf("query index %s: %v", index, err)
	}
	if n != 1 {
		t.Errorf("expected %s on %s matching %q, found %d", index, table, likePattern, n)
	}
}
