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

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func TestUserRepository_Create_success(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	email, err := user.NewEmail("test@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	password, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}

	u, err := repo.Create(context.Background(), email, "Test User", password)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(u.Email()) != "test@example.com" {
		t.Errorf("expected email test@example.com, got %s", u.Email())
	}
	if u.DisplayName() != "Test User" {
		t.Errorf("expected display name Test User, got %s", u.DisplayName())
	}
}

func TestUserRepository_FindByEmail_success(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	email, err := user.NewEmail("find@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	password, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	_, err = repo.Create(context.Background(), email, "Find User", password)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	found, err := repo.FindByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(found.Email()) != "find@example.com" {
		t.Errorf("expected email find@example.com, got %s", found.Email())
	}
}

func TestUserRepository_FindByEmail_notFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	email, err := user.NewEmail("notfound@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	_, err = repo.FindByEmail(context.Background(), email)
	if !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
}

func TestUserRepository_Create_duplicateEmail_returnsEmailTaken(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	email, err := user.NewEmail("dup@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	password, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}

	_, err = repo.Create(context.Background(), email, "User1", password)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}

	_, err = repo.Create(context.Background(), email, "User2", password)
	if !errors.Is(err, user.ErrEmailTaken) {
		t.Errorf("expected ErrEmailTaken, got %v", err)
	}
}

func createLockTestUser(t *testing.T, repo user.Repository) user.User {
	t.Helper()
	email, err := user.NewEmail("lock-" + uuid.New().String() + "@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	password, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	u, err := repo.Create(context.Background(), email, "Lock User", password)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}

// setLockColumns writes the lock columns directly so the read paths are
// checked independently of Update.
func setLockColumns(t *testing.T, id uuid.UUID, count int, lockedUntil *time.Time) {
	t.Helper()
	_, err := testPool.Exec(context.Background(),
		"UPDATE users SET failed_login_count = $2, locked_until = $3 WHERE id = $1", id, count, lockedUntil)
	if err != nil {
		t.Fatalf("set lock columns: %v", err)
	}
}

func assertLockState(t *testing.T, got user.User, wantCount int, wantLockedUntil *time.Time) {
	t.Helper()
	if got.FailedLoginCount() != wantCount {
		t.Errorf("failed login count: got %d, want %d", got.FailedLoginCount(), wantCount)
	}
	gotLockedUntil := got.LockedUntil()
	switch {
	case wantLockedUntil == nil && gotLockedUntil != nil:
		t.Errorf("locked until: got %v, want nil", *gotLockedUntil)
	case wantLockedUntil != nil && gotLockedUntil == nil:
		t.Errorf("locked until: got nil, want %v", *wantLockedUntil)
	case wantLockedUntil != nil && !gotLockedUntil.Equal(*wantLockedUntil):
		t.Errorf("locked until: got %v, want %v", *gotLockedUntil, *wantLockedUntil)
	}
}

// lockTime is truncated to microseconds, the precision of TIMESTAMPTZ.
func lockTime() time.Time {
	return time.Now().Add(user.LockDuration).Truncate(time.Microsecond)
}

func TestUserRepository_NewUser_HasNoFailuresAndNoLock(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)

	got, err := repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertLockState(t, got, 0, nil)
}

func TestUserRepository_FailedLoginCountOutOfRange_RejectedByCheckConstraint(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)

	for _, count := range []int{-1, user.MaxFailedLoginAttempts} {
		_, err := testPool.Exec(context.Background(),
			"UPDATE users SET failed_login_count = $2 WHERE id = $1", u.ID(), count)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("count %d: expected check violation, got %v", count, err)
		}
	}
}

func TestUserRepository_FindByEmail_RestoresLockColumns(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	lockedUntil := lockTime()
	setLockColumns(t, u.ID(), 3, &lockedUntil)

	got, err := repo.FindByEmail(context.Background(), u.Email())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertLockState(t, got, 3, &lockedUntil)
}

func TestUserRepository_FindByID_RestoresLockColumns(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	lockedUntil := lockTime()
	setLockColumns(t, u.ID(), 4, &lockedUntil)

	got, err := repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertLockState(t, got, 4, &lockedUntil)
}

func TestUserRepository_FindByIDForUpdate_ReturnsUserAndLocksRowUntilTxEnds(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	lockedUntil := lockTime()
	setLockColumns(t, u.ID(), 2, &lockedUntil)

	runInTestTx(t, func(ctx context.Context) {
		got, err := repo.FindByIDForUpdate(ctx, u.ID())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.ID() != u.ID() || got.Email() != u.Email() || got.PasswordHash() != u.PasswordHash() {
			t.Errorf("user mismatch: got %v %s", got.ID(), got.Email())
		}
		assertLockState(t, got, 2, &lockedUntil)

		err = lockOutsideTx("SELECT id FROM users WHERE id = $1 FOR UPDATE NOWAIT", u.ID())
		if !isLockNotAvailable(err) {
			t.Errorf("expected the users row to be locked, got %v", err)
		}
	})
}

func TestUserRepository_FindByIDForUpdate_NotFound_ReturnsErrUserNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	runInTestTx(t, func(ctx context.Context) {
		if _, err := repo.FindByIDForUpdate(ctx, uuid.New()); !errors.Is(err, user.ErrUserNotFound) {
			t.Errorf("expected ErrUserNotFound, got %v", err)
		}
	})
}

func TestUserRepository_FindByIDForUpdate_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)

	if _, err := repo.FindByIDForUpdate(context.Background(), u.ID()); err == nil {
		t.Error("expected an error outside a transaction")
	}
}

func TestUserRepository_Update_PersistsLockStateAndPasswordHash(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	newPassword, err := user.NewPassword("NewSecure2@")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	now := time.Now().Truncate(time.Microsecond)

	// Four failures leave the count at 4; the fifth locks and resets it.
	locked := u
	for range user.MaxFailedLoginAttempts {
		locked, _ = locked.RecordLoginFailure(now)
	}
	if err := repo.Update(context.Background(), locked.ResetPassword(newPassword)); err != nil {
		t.Fatalf("update reset: %v", err)
	}
	got, err := repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertLockState(t, got, 0, nil)
	if got.PasswordHash() != newPassword.Hash() {
		t.Error("expected the password hash to be updated")
	}

	failed, _ := got.RecordLoginFailure(now)
	failed, _ = failed.RecordLoginFailure(now)
	if err := repo.Update(context.Background(), failed); err != nil {
		t.Fatalf("update failures: %v", err)
	}
	got, err = repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertLockState(t, got, 2, nil)

	for range user.MaxFailedLoginAttempts - 2 {
		failed, _ = failed.RecordLoginFailure(now)
	}
	if err := repo.Update(context.Background(), failed); err != nil {
		t.Fatalf("update lock: %v", err)
	}
	got, err = repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	wantLockedUntil := now.Add(user.LockDuration)
	assertLockState(t, got, 0, &wantLockedUntil)
}

func TestUserRepository_Update_DeletedUser_ReturnsErrUserNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID()); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	if err := repo.Update(context.Background(), u.ClearLoginFailures()); !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
}

func TestUserRepository_FindByID_InvalidStoredEmail_ReturnsPlainErrorWithoutEmail(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	const storedEmail = "not-an-email"
	var id uuid.UUID
	err := testPool.QueryRow(context.Background(),
		`INSERT INTO users (email, display_name, password_hash) VALUES ($1, 'User', 'hash') RETURNING id`,
		storedEmail).Scan(&id)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	_, err = repo.FindByID(context.Background(), id)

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

func TestUserRepository_Update_PersistsEmailAndKeepsOtherUsers(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	other := createLockTestUser(t, repo)
	lockedUntil := lockTime()
	setLockColumns(t, u.ID(), 3, &lockedUntil)
	current, err := repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	newEmail := mustEmail(t, "changed@example.com")

	if err := repo.Update(context.Background(), current.ChangeEmail(newEmail)); err != nil {
		t.Fatalf("update: %v", err)
	}

	got, err := repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if got.Email() != newEmail {
		t.Errorf("email: got %s, want %s", got.Email(), newEmail)
	}
	if got.PasswordHash() != u.PasswordHash() {
		t.Error("expected the password hash to be kept")
	}
	assertLockState(t, got, 3, &lockedUntil)
	gotOther, err := repo.FindByID(context.Background(), other.ID())
	if err != nil {
		t.Fatalf("find other: %v", err)
	}
	if gotOther.Email() != other.Email() {
		t.Errorf("other user's email: got %s, want %s", gotOther.Email(), other.Email())
	}
}

func TestUserRepository_Update_EmailOfAnotherUser_ReturnsErrEmailTaken(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	other := createLockTestUser(t, repo)

	err := repo.Update(context.Background(), u.ChangeEmail(other.Email()))
	if !errors.Is(err, user.ErrEmailTaken) {
		t.Errorf("expected ErrEmailTaken, got %v", err)
	}
}

func TestUserRepository_Update_SetPassword_PersistsPasswordHash(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u, err := repo.CreateWithoutPassword(context.Background(), mustEmail(t, "set-password@example.com"), "SSO User")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	password, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	updated, err := u.SetPassword(password)
	if err != nil {
		t.Fatalf("set password: %v", err)
	}

	if err := repo.Update(context.Background(), updated); err != nil {
		t.Fatalf("update: %v", err)
	}

	got, err := repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if got.PasswordHash() != password.Hash() {
		t.Error("expected the password hash to be stored")
	}
}

func TestUserRepository_Delete_RemovesUserAndOwnedDataOnly(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	other := createLockTestUser(t, repo)
	token, otherToken := session.NewToken("deleted-user"), session.NewToken("remaining-user")
	createTestSession(t, sessRepo, u, token)
	createTestSession(t, sessRepo, other, otherToken)

	if err := repo.Delete(context.Background(), u.ID()); err != nil {
		t.Fatalf("delete: %v", err)
	}

	if _, err := repo.FindByID(context.Background(), u.ID()); !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
	// Counted directly because the session lookup joins users and would hide
	// an orphaned row.
	var sessions int
	if err := testPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM sessions WHERE user_id = $1", u.ID()).Scan(&sessions); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessions != 0 {
		t.Errorf("deleted user's sessions: got %d, want 0", sessions)
	}
	if _, err := repo.FindByID(context.Background(), other.ID()); err != nil {
		t.Errorf("find other user: %v", err)
	}
	if findTestSession(t, sessRepo, otherToken) == nil {
		t.Error("expected the other user's session to remain")
	}
}

func TestUserRepository_Delete_UnknownUser_ReturnsErrUserNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	if err := repo.Delete(context.Background(), uuid.New()); !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
}

// Deleting an account relies on every table reachable from users cascading,
// so a new table that forgets ON DELETE CASCADE must fail here (SPEC-014).
func TestUsersTable_ForeignKeysReachableFromUsers_AllCascadeOnDelete(t *testing.T) {
	rows, err := testPool.Query(context.Background(),
		`WITH RECURSIVE reachable(rel) AS (
		     SELECT 'users'::regclass::oid
		     UNION
		     SELECT c.conrelid FROM pg_constraint c JOIN reachable r ON c.confrelid = r.rel
		     WHERE c.contype = 'f'
		 )
		 SELECT conrelid::regclass::text, conname::text, confdeltype::text FROM pg_constraint
		 WHERE contype = 'f' AND confrelid IN (SELECT rel FROM reachable)`)
	if err != nil {
		t.Fatalf("select foreign keys: %v", err)
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var table, name, deleteAction string
		if err := rows.Scan(&table, &name, &deleteAction); err != nil {
			t.Fatalf("scan: %v", err)
		}
		tables[table] = true
		if deleteAction != "c" {
			t.Errorf("%s.%s: got delete action %q, want cascade", table, name, deleteAction)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate foreign keys: %v", err)
	}
	// One table that references users directly and one that only does so
	// through events, so that a broken query cannot pass by finding nothing.
	for _, table := range []string{"sessions", "event_shares"} {
		if !tables[table] {
			t.Errorf("expected the foreign keys of %s to be checked", table)
		}
	}
}
