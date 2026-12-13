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
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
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

	u := inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.Create(ctx, email, "Test User", password)
	})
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
	inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.Create(ctx, email, "Find User", password)
	})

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

	inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.Create(ctx, email, "User1", password)
	})

	err = db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		_, err := repo.Create(ctx, email, "User2", password)
		return err
	})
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
	return inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.Create(ctx, email, "Lock User", password)
	})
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
	inTx(t, func(ctx context.Context) error {
		return repo.Update(ctx, locked.ResetPassword(newPassword))
	})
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
	inTx(t, func(ctx context.Context) error {
		return repo.Update(ctx, failed)
	})
	got, err = repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertLockState(t, got, 2, nil)

	for range user.MaxFailedLoginAttempts - 2 {
		failed, _ = failed.RecordLoginFailure(now)
	}
	inTx(t, func(ctx context.Context) error {
		return repo.Update(ctx, failed)
	})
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

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.Update(ctx, u.ClearLoginFailures())
	})
	if !errors.Is(err, user.ErrUserNotFound) {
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

	inTx(t, func(ctx context.Context) error {
		return repo.Update(ctx, current.ChangeEmail(newEmail))
	})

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

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.Update(ctx, u.ChangeEmail(other.Email()))
	})
	if !errors.Is(err, user.ErrEmailTaken) {
		t.Errorf("expected ErrEmailTaken, got %v", err)
	}
}

func TestUserRepository_Update_SetPassword_PersistsPasswordHash(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := inTxValue(t, func(ctx context.Context) (user.User, error) {
		return repo.CreateWithoutPassword(ctx, mustEmail(t, "set-password@example.com"), "SSO User")
	})
	password, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	updated, err := u.SetPassword(password)
	if err != nil {
		t.Fatalf("set password: %v", err)
	}

	inTx(t, func(ctx context.Context) error {
		return repo.Update(ctx, updated)
	})

	got, err := repo.FindByID(context.Background(), u.ID())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if got.PasswordHash() != password.Hash() {
		t.Error("expected the password hash to be stored")
	}
}

// seedOwnedData stores one row of everything an account can own and returns
// the account's event.
func seedOwnedData(t *testing.T, u user.User) uuid.UUID {
	t.Helper()
	now := time.Now()
	eventID := insertEvent(t, u.ID(), "Owned event", now, now.Add(time.Hour))
	seriesID := insertSeries(t, u.ID())
	insertEventTag(t, eventID, createTestTag(t, u.ID(), "Owned tag").ID(), 0)
	key := u.ID().String()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE events SET series_id = $2 WHERE id = $1", []any{eventID, seriesID}},
		{"INSERT INTO recurring_series_exceptions (series_id, excluded_date) VALUES ($1, CURRENT_DATE)", []any{seriesID}},
		{`INSERT INTO event_shares (event_id, token_hash, expires_at)
		  VALUES ($1, $2, NOW() + INTERVAL '1 hour')`, []any{eventID, key}},
		{`INSERT INTO sessions (user_id, token_hash, expires_at)
		  VALUES ($1, $2, NOW() + INTERVAL '1 hour')`, []any{u.ID(), key}},
		{`INSERT INTO email_notifications (user_id, recipient_email, kind, status, next_attempt_at)
		  VALUES ($1, $2, 'account_locked', 'pending', NOW())`, []any{u.ID(), string(u.Email())}},
		{`INSERT INTO password_reset_tokens (user_id, token_hash, expires_at)
		  VALUES ($1, $2, NOW() + INTERVAL '1 hour')`, []any{u.ID(), key}},
		{"INSERT INTO user_identities (user_id, provider, subject) VALUES ($1, 'mock', $2)", []any{u.ID(), key}},
		{`INSERT INTO sso_link_requests (token_hash, user_id, provider, subject, email, expires_at)
		  VALUES ($2, $1, 'mock', $2, $3, NOW() + INTERVAL '1 hour')`, []any{u.ID(), key, string(u.Email())}},
	} {
		if _, err := testPool.Exec(context.Background(), stmt.sql, stmt.args...); err != nil {
			t.Fatalf("seed owned data %q: %v", stmt.sql, err)
		}
	}
	return eventID
}

func TestUserRepository_Delete_RemovesUserAndOwnedDataOnly(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)
	u := createLockTestUser(t, repo)
	other := createLockTestUser(t, repo)
	eventID, otherEventID := seedOwnedData(t, u), seedOwnedData(t, other)
	insertSubscription(t, eventID, other.ID())
	insertSubscription(t, otherEventID, u.ID())

	// Children are counted through a whole-table count because a row orphaned
	// by the delete could no longer be joined to its owner.
	counts := []struct {
		sql  string
		want int
	}{
		{"SELECT COUNT(*) FROM users", 1},
		{"SELECT COUNT(*) FROM sessions", 1},
		{"SELECT COUNT(*) FROM events", 1},
		{"SELECT COUNT(*) FROM event_shares", 1},
		{"SELECT COUNT(*) FROM tags", 1},
		{"SELECT COUNT(*) FROM event_tags", 1},
		{"SELECT COUNT(*) FROM recurring_event_series", 1},
		{"SELECT COUNT(*) FROM recurring_series_exceptions", 1},
		{"SELECT COUNT(*) FROM email_notifications", 1},
		{"SELECT COUNT(*) FROM password_reset_tokens", 1},
		{"SELECT COUNT(*) FROM user_identities", 1},
		{"SELECT COUNT(*) FROM sso_link_requests", 1},
		// Both directions go: u's subscription, and the one to u's event.
		{"SELECT COUNT(*) FROM event_subscriptions", 0},
	}
	for _, c := range counts {
		if got := countRows(t, c.sql); got != 2 {
			t.Fatalf("%s before delete: got %d rows, want 2", c.sql, got)
		}
	}

	inTx(t, func(ctx context.Context) error {
		return repo.Delete(ctx, u.ID())
	})

	for _, c := range counts {
		if got := countRows(t, c.sql); got != c.want {
			t.Errorf("%s after delete: got %d rows, want %d", c.sql, got, c.want)
		}
	}
	if _, err := repo.FindByID(context.Background(), u.ID()); !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
	if got := countRows(t, "SELECT COUNT(*) FROM events WHERE id = $1", otherEventID); got != 1 {
		t.Errorf("other user's event: got %d rows, want 1", got)
	}
}

func TestUserRepository_Delete_UnknownUser_ReturnsErrUserNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserRepository(testPool, testTracerProvider)

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.Delete(ctx, uuid.New())
	})
	if !errors.Is(err, user.ErrUserNotFound) {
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
