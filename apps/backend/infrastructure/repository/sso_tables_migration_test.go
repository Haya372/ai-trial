//go:build integration

package repository_test

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-migrate/migrate/v4"
)

const ssoTablesMigrationVersion = 16

func tableExists(t *testing.T, table string) bool {
	t.Helper()
	var exists bool
	if err := testPool.QueryRow(context.Background(),
		"SELECT to_regclass($1) IS NOT NULL", "public."+table).Scan(&exists); err != nil {
		t.Fatalf("check table %s: %v", table, err)
	}
	return exists
}

func TestSSOTablesMigration_DownDropsTables(t *testing.T) {
	setupTest(t)
	assertMigrationDownDropsTables(t, ssoTablesMigrationVersion, []string{"sso_authorizations", "sso_link_requests"})
}

// assertMigrationDownDropsTables migrates down to just before version, checks
// that the tables are gone, and migrates back up so later tests see them.
func assertMigrationDownDropsTables(t *testing.T, version uint, tables []string) {
	t.Helper()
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
		for _, table := range tables {
			if !tableExists(t, table) {
				t.Errorf("expected migrate up to recreate %s", table)
			}
		}
	})
	for _, table := range tables {
		if !tableExists(t, table) {
			t.Fatalf("expected %s to exist before down", table)
		}
	}

	if err := mg.Migrate(version - 1); err != nil {
		t.Fatalf("migrate down: %v", err)
	}

	for _, table := range tables {
		if tableExists(t, table) {
			t.Errorf("expected %s to be dropped after down", table)
		}
	}
}
