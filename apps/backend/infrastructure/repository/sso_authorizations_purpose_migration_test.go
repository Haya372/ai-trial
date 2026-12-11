//go:build integration

package repository_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
)

const ssoAuthorizationsPurposeMigrationVersion = 19

func ssoAuthorizationPurposes(t *testing.T) map[string]string {
	t.Helper()
	rows, err := testPool.Query(context.Background(), "SELECT state_hash, purpose FROM sso_authorizations")
	if err != nil {
		t.Fatalf("query purposes: %v", err)
	}
	defer rows.Close()
	purposes := map[string]string{}
	for rows.Next() {
		var hash, purpose string
		if err := rows.Scan(&hash, &purpose); err != nil {
			t.Fatalf("scan purpose: %v", err)
		}
		purposes[hash] = purpose
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read purposes: %v", err)
	}
	return purposes
}

// newRestoredMigrate returns a migrate that is migrated back up when the test
// ends.
func newRestoredMigrate(t *testing.T) *migrate.Migrate {
	t.Helper()
	mg, err := migrate.New("file://../../db/migrations", testMigrateDSN)
	if err != nil {
		t.Fatalf("create migrate: %v", err)
	}
	t.Cleanup(func() {
		if err := mg.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
			t.Errorf("migrate up: %v", err)
		}
		if srcErr, dbErr := mg.Close(); srcErr != nil || dbErr != nil {
			t.Errorf("close migrate: source %v, database %v", srcErr, dbErr)
		}
	})
	return mg
}

func TestSSOAuthorizationsPurposeMigration_ExistingRowsBecomeLoginAndDownDropsReauthRows(t *testing.T) {
	setupTest(t)
	ctx := context.Background()
	mg := newRestoredMigrate(t)

	if _, err := testPool.Exec(ctx,
		`INSERT INTO sso_authorizations (state_hash, provider, code_verifier, nonce, purpose, user_id, expires_at)
		 VALUES ('login-hash', 'mock', 'v', 'n', 'login', NULL, NOW() + INTERVAL '10 minutes'),
		        ('reauth-hash', 'mock', 'v', 'n', 'reauth', $1, NOW() + INTERVAL '10 minutes')`,
		createTestUser(t).ID()); err != nil {
		t.Fatalf("insert rows: %v", err)
	}

	if err := mg.Migrate(ssoAuthorizationsPurposeMigrationVersion - 1); err != nil {
		t.Fatalf("migrate down: %v", err)
	}

	var columns []string
	if err := testPool.QueryRow(ctx,
		`SELECT array_agg(column_name::text) FROM information_schema.columns
		 WHERE table_schema = 'public' AND table_name = 'sso_authorizations'`).Scan(&columns); err != nil {
		t.Fatalf("query columns: %v", err)
	}
	for _, column := range []string{"purpose", "user_id"} {
		if slices.Contains(columns, column) {
			t.Errorf("column %s exists after down", column)
		}
	}

	if err := mg.Up(); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	// Had down kept the reauth row, it would be usable as a login request.
	got := ssoAuthorizationPurposes(t)
	if len(got) != 1 || got["login-hash"] != string(ssoauthorization.PurposeLogin) {
		t.Errorf("purposes after down and up = %v, want only login-hash as login", got)
	}
}

func TestSSOAuthorizationsPurposeMigration_DownDropsReauthRowCommittedWhileItWaits(t *testing.T) {
	setupTest(t)
	ctx := context.Background()
	userID := createTestUser(t).ID()
	mg := newRestoredMigrate(t)
	if err := mg.Migrate(ssoAuthorizationsPurposeMigrationVersion); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("migrate to the purpose migration: %v", err)
	}

	tx, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) }) //nolint:errcheck // fails only after the commit below
	if _, err := tx.Exec(ctx,
		`INSERT INTO sso_authorizations (state_hash, provider, code_verifier, nonce, purpose, user_id, expires_at)
		 VALUES ('reauth-hash', 'mock', 'v', 'n', 'reauth', $1, NOW() + INTERVAL '10 minutes')`, userID); err != nil {
		t.Fatalf("insert reauth row: %v", err)
	}

	down := make(chan error, 1)
	go func() { down <- mg.Steps(-1) }()
	waitForBlockedTableLock(t)
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := <-down; err != nil {
		t.Fatalf("migrate down: %v", err)
	}

	if n := countSSOAuthorizationsByStateHash(t, "reauth-hash"); n != 0 {
		t.Errorf("reauth rows after down = %d, want 0", n)
	}
}

// Deleting a user locks users and then, through the cascade,
// sso_authorizations.
func TestSSOAuthorizationsPurposeMigration_DownDoesNotDeadlockWithUserDeletion(t *testing.T) {
	setupTest(t)
	ctx := context.Background()
	userID := createTestUser(t).ID()
	mg := newRestoredMigrate(t)
	if err := mg.Migrate(ssoAuthorizationsPurposeMigrationVersion); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("migrate to the purpose migration: %v", err)
	}

	tx, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) }) //nolint:errcheck // fails only after the commit below
	// The lock that DELETE takes before it cascades.
	if _, err := tx.Exec(ctx, "LOCK TABLE users IN ROW EXCLUSIVE MODE"); err != nil {
		t.Fatalf("lock users: %v", err)
	}

	down := make(chan error, 1)
	go func() { down <- mg.Steps(-1) }()
	waitForBlockedTableLock(t)
	if _, err := tx.Exec(ctx, "DELETE FROM users WHERE id = $1", userID); err != nil {
		t.Errorf("delete user: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Errorf("commit: %v", err)
	}
	if err := <-down; err != nil {
		t.Errorf("migrate down: %v", err)
	}
}

func waitForBlockedTableLock(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var blocked bool
		if err := testPool.QueryRow(context.Background(),
			"SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'relation' AND NOT granted)",
		).Scan(&blocked); err != nil {
			t.Fatalf("query locks: %v", err)
		}
		if blocked {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("nothing waited for a table lock")
}
