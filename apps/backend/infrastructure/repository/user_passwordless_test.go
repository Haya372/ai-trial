//go:build integration

package repository_test

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func mustEmail(t *testing.T, s string) user.Email {
	t.Helper()
	email, err := user.NewEmail(s)
	if err != nil {
		t.Fatalf("user.NewEmail(%q): %v", s, err)
	}
	return email
}

func passwordHashIsNull(t *testing.T, id uuid.UUID) bool {
	t.Helper()
	var isNull bool
	err := testPool.QueryRow(context.Background(),
		"SELECT password_hash IS NULL FROM users WHERE id = $1", id).Scan(&isNull)
	if err != nil {
		t.Fatalf("select password_hash: %v", err)
	}
	return isNull
}

func setPasswordHashNull(t *testing.T, id uuid.UUID) {
	t.Helper()
	if _, err := testPool.Exec(context.Background(),
		"UPDATE users SET password_hash = NULL WHERE id = $1", id); err != nil {
		t.Fatalf("set password_hash NULL: %v", err)
	}
}

func TestUserRepository_Create_WithoutPassword_StoresNull(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	u := inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.Create(ctx, mustEmail(t, "sso@example.com"), "SSO User", user.Password{})
	})
	if u.HasPassword() {
		t.Error("expected the created user to have no password")
	}
	if !passwordHashIsNull(t, u.ID()) {
		t.Error("expected password_hash to be NULL")
	}
}

func TestUserRepository_Create_WithPassword_StoresHash(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	u := createLockTestUser(t, repo)

	if passwordHashIsNull(t, u.ID()) {
		t.Error("expected password_hash to be stored")
	}
}

func TestUserRepository_Update_WithoutPassword_StoresNull(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	passwordless, err := user.Restore(user.RestoreParams{
		ID: u.ID(), Email: u.Email(), DisplayName: u.DisplayName(),
	})
	if err != nil {
		t.Fatalf("user.Restore: %v", err)
	}

	inTx(t, func(ctx context.Context) error {
		return repo.Update(ctx, passwordless)
	})
	if !passwordHashIsNull(t, u.ID()) {
		t.Error("expected password_hash to be NULL")
	}
}

func TestUserRepository_NullPasswordHash_RestoredWithoutPassword(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	setPasswordHashNull(t, u.ID())

	byEmail, err := repo.FindByEmail(context.Background(), u.Email())
	if err != nil {
		t.Fatalf("find by email: %v", err)
	}
	byID, err := repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("find by id: %v", err)
	}
	var forUpdate user.User
	runInTestTx(t, func(ctx context.Context) {
		forUpdate, err = repo.FindByIDForUpdate(ctx, u.ID())
		if err != nil {
			t.Fatalf("find by id for update: %v", err)
		}
	})
	all, err := repo.FindAllByEmailIgnoringCase(context.Background(), u.Email())
	if err != nil {
		t.Fatalf("find all by email: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("find all by email: got %d users, want 1", len(all))
	}

	for name, got := range map[string]user.User{
		"FindByEmail": byEmail, "FindByID": byID, "FindByIDForUpdate": forUpdate,
		"FindAllByEmailIgnoringCase": all[0],
	} {
		if got.HasPassword() {
			t.Errorf("%s: expected no password", name)
		}
	}
}

func TestUserRepository_EmptyPasswordHash_RejectedByCheckConstraint(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)

	_, err := testPool.Exec(context.Background(),
		"UPDATE users SET password_hash = '' WHERE id = $1", u.ID())
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("expected check violation, got %v", err)
	}
}

func TestUserRepository_FindAllByEmailIgnoringCase_ReturnsAllCaseInsensitiveMatchesInCreationOrder(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	password, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	first := inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.Create(ctx, mustEmail(t, "Mixed@Example.com"), "First", password)
	})
	second := inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.Create(ctx, mustEmail(t, "mixed@example.com"), "Second", user.Password{})
	})
	inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.Create(ctx, mustEmail(t, "other@example.com"), "Other", password)
	})

	got, err := repo.FindAllByEmailIgnoringCase(context.Background(), mustEmail(t, "MIXED@example.COM"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d users, want 2", len(got))
	}
	if got[0].ID() != first.ID() || got[1].ID() != second.ID() {
		t.Errorf("got ids [%s %s], want [%s %s]", got[0].ID(), got[1].ID(), first.ID(), second.ID())
	}
	if got[0].Email() != "Mixed@Example.com" || !got[0].HasPassword() {
		t.Errorf("first: got email %s, has password %v", got[0].Email(), got[0].HasPassword())
	}
	if got[1].Email() != "mixed@example.com" || got[1].HasPassword() {
		t.Errorf("second: got email %s, has password %v", got[1].Email(), got[1].HasPassword())
	}
}

func TestUserRepository_FindAllByEmailIgnoringCase_NoMatch_ReturnsEmpty(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	createLockTestUser(t, repo)

	got, err := repo.FindAllByEmailIgnoringCase(context.Background(), mustEmail(t, "nobody@example.com"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %d users, want 0", len(got))
	}
}

const lowerEmailIndexDef = "CREATE INDEX idx_users_lower_email ON public.users USING btree (lower(email))"

func usersIndexDef(t *testing.T, name string) (string, bool) {
	t.Helper()
	var def string
	err := testPool.QueryRow(context.Background(),
		"SELECT indexdef FROM pg_indexes WHERE tablename = 'users' AND indexname = $1", name).Scan(&def)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false
	}
	if err != nil {
		t.Fatalf("select indexdef: %v", err)
	}
	return def, true
}

func TestUsersTable_LowerEmailIndex_IsNonUnique(t *testing.T) {
	def, ok := usersIndexDef(t, "idx_users_lower_email")
	if !ok {
		t.Fatal("idx_users_lower_email not found")
	}
	if def != lowerEmailIndexDef {
		t.Errorf("got %q, want %q", def, lowerEmailIndexDef)
	}
}

func passwordHashNullable(t *testing.T) bool {
	t.Helper()
	var nullable string
	err := testPool.QueryRow(context.Background(),
		`SELECT is_nullable FROM information_schema.columns
		 WHERE table_name = 'users' AND column_name = 'password_hash'`).Scan(&nullable)
	if err != nil {
		t.Fatalf("select is_nullable: %v", err)
	}
	return nullable == "YES"
}

func passwordHashCheckExists(t *testing.T) bool {
	t.Helper()
	var exists bool
	err := testPool.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM pg_constraint
		 WHERE conrelid = 'users'::regclass AND conname = 'users_password_hash_not_empty')`).Scan(&exists)
	if err != nil {
		t.Fatalf("select constraint: %v", err)
	}
	return exists
}

func TestUsersPasswordlessMigration_DownRestoresPreviousSchema(t *testing.T) {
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
		if !passwordHashNullable(t) || !passwordHashCheckExists(t) {
			t.Error("expected migrate up to reapply the passwordless schema")
		}
		if _, ok := usersIndexDef(t, "idx_users_lower_email"); !ok {
			t.Error("expected migrate up to recreate idx_users_lower_email")
		}
	})

	if err := mg.Migrate(passwordlessMigrationVersion - 1); err != nil {
		t.Fatalf("migrate down: %v", err)
	}

	if passwordHashNullable(t) {
		t.Error("expected password_hash to be NOT NULL after down")
	}
	if passwordHashCheckExists(t) {
		t.Error("expected the empty-hash check to be dropped after down")
	}
	if _, ok := usersIndexDef(t, "idx_users_lower_email"); ok {
		t.Error("expected idx_users_lower_email to be dropped after down")
	}
}

const passwordlessMigrationVersion = 14

func TestUserRepository_CreateWithoutPassword_StoresNullAndReturnsPasswordlessUser(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	u := inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.CreateWithoutPassword(ctx, mustEmail(t, "Sso@Example.com"), "SSO User")
	})
	if u.HasPassword() {
		t.Error("expected the created user to have no password")
	}
	if u.Email() != "Sso@Example.com" || u.DisplayName() != "SSO User" {
		t.Errorf("got email %q and display name %q", u.Email(), u.DisplayName())
	}
	if !passwordHashIsNull(t, u.ID()) {
		t.Error("expected password_hash to be NULL")
	}
}

func TestUserRepository_CreateWithoutPassword_DuplicateEmail_ReturnsErrEmailTaken(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	email := mustEmail(t, "taken@example.com")
	inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.CreateWithoutPassword(ctx, email, "First")
	})

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		_, err := repo.CreateWithoutPassword(ctx, email, "Second")
		return err
	})
	if !errors.Is(err, user.ErrEmailTaken) {
		t.Errorf("expected ErrEmailTaken, got %v", err)
	}
}

// tryEmailLockOutsideTx tries the advisory lock that LockEmailIgnoringCase
// takes on a pool connection outside the caller's transaction, and reports
// whether it was free.
//
//nolint:contextcheck,nolintlint // must not join the caller's transaction
func tryEmailLockOutsideTx(t *testing.T, email string) bool {
	t.Helper()
	var acquired bool
	err := testPool.QueryRow(context.Background(),
		"SELECT pg_try_advisory_lock(hashtext(lower($1::text)))", email).Scan(&acquired)
	if err != nil {
		t.Fatalf("try advisory lock: %v", err)
	}
	if acquired {
		if _, err := testPool.Exec(context.Background(),
			"SELECT pg_advisory_unlock(hashtext(lower($1::text)))", email); err != nil {
			t.Fatalf("advisory unlock: %v", err)
		}
	}
	return acquired
}

func TestUserRepository_LockEmailIgnoringCase_HoldsLockForAnyCaseUntilTxEnds(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	runInTestTx(t, func(ctx context.Context) {
		if err := repo.LockEmailIgnoringCase(ctx, mustEmail(t, "alice@example.com")); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tryEmailLockOutsideTx(t, "Alice@Example.com") {
			t.Error("expected the lock to be held for an address that differs only in case")
		}
	})

	if !tryEmailLockOutsideTx(t, "alice@example.com") {
		t.Error("expected the lock to be released when the transaction ends")
	}
}

func TestUserRepository_LockEmailIgnoringCase_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	if err := repo.LockEmailIgnoringCase(context.Background(), mustEmail(t, "alice@example.com")); err == nil {
		t.Error("expected an error outside a transaction")
	}
}
