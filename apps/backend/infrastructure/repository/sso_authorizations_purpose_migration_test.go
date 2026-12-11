//go:build integration

package repository_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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

const insertReauthRowSQL = `INSERT INTO sso_authorizations
	(state_hash, provider, code_verifier, nonce, purpose, user_id, expires_at)
	VALUES ('reauth-hash', 'mock', 'v', 'n', 'reauth', $1, NOW() + INTERVAL '10 minutes')`

type txStep func(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error

func execStep(sql string, withUserID bool) txStep {
	return func(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
		args := []any{}
		if withUserID {
			args = append(args, userID)
		}
		_, err := tx.Exec(ctx, sql, args...)
		return err
	}
}

// downDuringTx runs before in a transaction, rolls the purpose migration back
// once it waits for a lock on waitTable, then runs after, if any, and commits. It
// returns the error of the rollback.
func downDuringTx(t *testing.T, before txStep, waitTable string, after txStep) error {
	t.Helper()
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
	if err := before(ctx, tx, userID); err != nil {
		_ = tx.Rollback(ctx) //nolint:errcheck // the test has already failed
		t.Fatalf("before the rollback: %v", err)
	}

	down := make(chan error, 1)
	go func() { down <- mg.Steps(-1) }()
	waitDown := sync.OnceValue(func() error { return <-down })
	// Registered after newRestoredMigrate, so this runs before its migrate up,
	// which would otherwise race the rollback still in progress.
	t.Cleanup(func() {
		_ = tx.Rollback(ctx) //nolint:errcheck // fails only after the commit below
		if err := waitDown(); err != nil {
			// The down file runs as one implicit transaction (LOCK TABLE in it
			// would fail otherwise), so a failed rollback leaves the schema at
			// this version, only marked dirty.
			if err := mg.Force(ssoAuthorizationsPurposeMigrationVersion); err != nil {
				t.Errorf("force version: %v", err)
			}
		}
	})
	waitForBlockedLock(t, waitTable)
	if after == nil {
		after = func(context.Context, pgx.Tx, uuid.UUID) error { return nil }
	}
	if err := after(ctx, tx, userID); err != nil {
		t.Errorf("while the rollback waits: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Errorf("commit: %v", err)
	}
	return waitDown()
}

func TestSSOAuthorizationsPurposeMigration_DownDropsReauthRowCommittedWhileItWaits(t *testing.T) {
	setupTest(t)

	err := downDuringTx(t, execStep(insertReauthRowSQL, true), "sso_authorizations", nil)
	if err != nil {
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

	err := downDuringTx(t, execStep("LOCK TABLE users IN ROW EXCLUSIVE MODE", false), "users",
		execStep("DELETE FROM users WHERE id = $1", true))
	if err != nil {
		t.Errorf("migrate down: %v", err)
	}
}

// Signing in locks the user's row and then updates it in one transaction
// (usecase/auth/login.go).
func TestSSOAuthorizationsPurposeMigration_DownDoesNotDeadlockWithSignIn(t *testing.T) {
	setupTest(t)

	err := downDuringTx(t, execStep("SELECT id FROM users WHERE id = $1 FOR UPDATE", true), "users",
		execStep("UPDATE users SET display_name = display_name WHERE id = $1", true))
	if err != nil {
		t.Errorf("migrate down: %v", err)
	}
}

// Inserting a reauth request locks sso_authorizations and then, through the
// foreign key check, users.
func TestSSOAuthorizationsPurposeMigration_DownDoesNotDeadlockWithReauthInsertOrBlockReads(t *testing.T) {
	setupTest(t)

	err := downDuringTx(t, execStep("LOCK TABLE sso_authorizations IN ROW EXCLUSIVE MODE", false),
		"sso_authorizations",
		func(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
			readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			var n int
			if err := testPool.QueryRow(readCtx, "SELECT COUNT(*) FROM users").Scan(&n); err != nil {
				return fmt.Errorf("read users from another connection: %w", err)
			}
			return execStep(insertReauthRowSQL, true)(ctx, tx, userID)
		})
	if err != nil {
		t.Errorf("migrate down: %v", err)
	}
	if n := countSSOAuthorizationsByStateHash(t, "reauth-hash"); n != 0 {
		t.Errorf("reauth rows after down = %d, want 0", n)
	}
}

func waitForBlockedLock(t *testing.T, table string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var blocked bool
		if err := testPool.QueryRow(context.Background(),
			"SELECT EXISTS (SELECT 1 FROM pg_locks WHERE relation = $1::text::regclass AND NOT granted)",
			table).Scan(&blocked); err != nil {
			t.Fatalf("query locks: %v", err)
		}
		if blocked {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("nothing waited for a lock on %s", table)
}
