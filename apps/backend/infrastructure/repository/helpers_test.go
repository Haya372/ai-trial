//go:build integration

package repository_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/Haya372/ai-trial/backend/infrastructure/db"
)

const testEventURL = "https://example.com"

var (
	testPool           *pgxpool.Pool
	testMigrateDSN     string
	testLogger                              = slog.New(slog.DiscardHandler)
	testTracerProvider trace.TracerProvider = noop.NewTracerProvider()
)

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

// runTests holds the setup so that its deferred cleanup runs before
// TestMain exits: os.Exit skips deferred calls.
func runTests(m *testing.M) int {
	ctx := context.Background()

	c, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithDatabase("testdb"),
		tcpostgres.WithUsername("test"),
		tcpostgres.WithPassword("test"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		panic("start postgres container: " + err.Error())
	}
	defer func() {
		if err := c.Terminate(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "terminate postgres container: %v\n", err)
		}
	}()

	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		panic("get connection string: " + err.Error())
	}

	testPool, err = db.NewPool(ctx, dsn)
	if err != nil {
		panic("connect to postgres: " + err.Error())
	}
	defer testPool.Close()

	// golang-migrate の pgx5 ドライバは pgx5:// スキームを要求する
	testMigrateDSN = strings.Replace(dsn, "postgres://", "pgx5://", 1)
	mg, err := migrate.New("file://../../db/migrations", testMigrateDSN)
	if err != nil {
		panic("create migrate: " + err.Error())
	}
	if err := mg.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		panic("migrate up: " + err.Error())
	}

	return m.Run()
}

func setupTest(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		_, err := testPool.Exec(context.Background(),
			"TRUNCATE TABLE events, sessions, users, sso_authorizations RESTART IDENTITY CASCADE")
		if err != nil {
			t.Errorf("truncate tables: %v", err)
		}
	})
}

// inTx runs fn inside a transaction that commits on success and rolls back on
// error. Unlike runInTestTx it does not force a rollback, so rows inserted
// inside fn are visible to later queries in the same test.
func inTx(t *testing.T, fn func(ctx context.Context) error) {
	t.Helper()
	if err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), fn); err != nil {
		t.Fatalf("inTx: %v", err)
	}
}

// inTxValue is like inTx but lets fn return a value alongside the error.
func inTxValue[T any](t *testing.T, fn func(ctx context.Context) (T, error)) T {
	t.Helper()
	var v T
	if err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		var err error
		v, err = fn(ctx)
		return err
	}); err != nil {
		t.Fatalf("inTxValue: %v", err)
	}
	return v
}

// runTx runs fn in a transaction and returns fn's error, for tests that
// assert on the error a write returns (ADR-047).
func runTx(fn func(ctx context.Context) error) error {
	return db.NewPgxTxManager(testPool).RunInTx(context.Background(), fn)
}

// runTxValue is runTx for a write that also returns a value.
func runTxValue[T any](fn func(ctx context.Context) (T, error)) (T, error) {
	var v T
	err := runTx(func(ctx context.Context) error {
		var err error
		v, err = fn(ctx)
		return err
	})
	return v, err
}

// countRowsInTx counts rows through the transaction in ctx, so it sees the
// transaction's own uncommitted writes.
func countRowsInTx(t *testing.T, ctx context.Context, sql string, args ...any) int {
	t.Helper()
	tx, ok := db.GetTx(ctx)
	if !ok {
		t.Fatal("countRowsInTx: no transaction in ctx")
	}
	var n int
	if err := tx.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}
