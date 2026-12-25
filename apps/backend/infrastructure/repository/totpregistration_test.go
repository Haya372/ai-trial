//go:build integration

package repository_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

const twoFactorPendingMigrationVersion = 22

func newTotpRegistrationRepo() totpregistration.Repository {
	return repository.NewTotpRegistrationRepository(testPool, testTracerProvider)
}

// createRegistrationTestSession returns a user and a session of that user,
// which a registration references.
func createRegistrationTestSession(t *testing.T) (uuid.UUID, uuid.UUID) {
	t.Helper()
	userID := createLockTestUser(t, repository.NewUserRepository(testPool, testTracerProvider)).ID()
	return userID, createSessionOf(t, userID)
}

func createSessionOf(t *testing.T, userID uuid.UUID) uuid.UUID {
	t.Helper()
	repo := repository.NewSessionRepository(testPool, testTracerProvider)
	s := inTxValue(t, func(ctx context.Context) (session.Session, error) {
		return repo.Create(ctx, userID, session.NewToken(uuid.NewString()).Hash(),
			time.Now().Add(time.Hour), session.IssuedViaPassword)
	})
	return s.ID()
}

// startRegistration truncates the time to microseconds, the precision of
// TIMESTAMPTZ, so restored values compare equal.
func startRegistration(
	t *testing.T,
	userID, sessionID uuid.UUID,
	now time.Time,
) totpregistration.TotpRegistration {
	t.Helper()
	r, _, err := totpregistration.Start(totpregistration.StartParams{
		UserID:    userID,
		SessionID: sessionID,
		Now:       now.Truncate(time.Microsecond),
	}, twofactortest.Cipher{Current: 1})
	if err != nil {
		t.Fatalf("start registration: %v", err)
	}
	return r
}

func saveRegistration(t *testing.T, repo totpregistration.Repository, r totpregistration.TotpRegistration) {
	t.Helper()
	inTx(t, func(ctx context.Context) error { return repo.Save(ctx, r) })
}

func countRegistrations(t *testing.T, userID uuid.UUID) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM totp_registrations WHERE user_id = $1", userID).Scan(&n); err != nil {
		t.Fatalf("count totp_registrations: %v", err)
	}
	return n
}

func assertSameRegistration(t *testing.T, got, want totpregistration.TotpRegistration) {
	t.Helper()
	if got.UserID() != want.UserID() {
		t.Errorf("UserID = %v, want %v", got.UserID(), want.UserID())
	}
	if !bytes.Equal(got.EncryptedSecret().Bytes(), want.EncryptedSecret().Bytes()) {
		t.Error("EncryptedSecret differs")
	}
	if got.KeyVersion() != want.KeyVersion() {
		t.Errorf("KeyVersion = %d, want %d", got.KeyVersion(), want.KeyVersion())
	}
	if got.SessionID() != want.SessionID() {
		t.Errorf("SessionID = %v, want %v", got.SessionID(), want.SessionID())
	}
	if !got.ExpiresAt().Equal(want.ExpiresAt()) {
		t.Errorf("ExpiresAt = %v, want %v", got.ExpiresAt(), want.ExpiresAt())
	}
	if !got.CreatedAt().Equal(want.CreatedAt()) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt(), want.CreatedAt())
	}
}

func TestTotpRegistrationRepository_Save_ThenFindByUserIDForUpdate_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	want := startRegistration(t, userID, sessionID, time.Now())
	saveRegistration(t, repo, want)

	got := inTxValue(t, func(ctx context.Context) (totpregistration.TotpRegistration, error) {
		return repo.FindByUserIDForUpdate(ctx, userID)
	})
	assertSameRegistration(t, got, want)
}

func TestTotpRegistrationRepository_Save_ReplacesOnlyThatUsersRegistration(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	otherUserID, otherSessionID := createRegistrationTestSession(t)
	saveRegistration(t, repo, startRegistration(t, userID, sessionID, time.Now().Add(-time.Minute)))
	other := startRegistration(t, otherUserID, otherSessionID, time.Now())
	saveRegistration(t, repo, other)
	// The new start may come from another session of the user, whose ID must
	// replace the old one.
	replacement := startRegistration(t, userID, createSessionOf(t, userID), time.Now())

	saveRegistration(t, repo, replacement)

	if n := countRegistrations(t, userID); n != 1 {
		t.Fatalf("registrations of the user = %d, want 1", n)
	}
	got := inTxValue(t, func(ctx context.Context) (totpregistration.TotpRegistration, error) {
		return repo.FindByUserIDForUpdate(ctx, userID)
	})
	assertSameRegistration(t, got, replacement)
	gotOther := inTxValue(t, func(ctx context.Context) (totpregistration.TotpRegistration, error) {
		return repo.FindByUserIDForUpdate(ctx, otherUserID)
	})
	assertSameRegistration(t, gotOther, other)
}

func TestTotpRegistrationRepository_Save_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)

	if err := repo.Save(context.Background(), startRegistration(t, userID, sessionID, time.Now())); err == nil {
		t.Error("expected an error outside a transaction")
	}
	if n := countRegistrations(t, userID); n != 0 {
		t.Errorf("registrations stored outside a transaction = %d, want 0", n)
	}
}

func TestTotpRegistrationRepository_FindByUserIDForUpdate_ReturnsExpiredRegistration(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	saveRegistration(t, repo, startRegistration(t, userID, sessionID, time.Now().Add(-time.Hour)))

	got := inTxValue(t, func(ctx context.Context) (totpregistration.TotpRegistration, error) {
		return repo.FindByUserIDForUpdate(ctx, userID)
	})
	if !got.IsExpired(time.Now()) {
		t.Error("expected the restored registration to be expired")
	}
}

func TestTotpRegistrationRepository_FindByUserIDForUpdate_NotFound_ReturnsErrNotFound(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, _ := createRegistrationTestSession(t)

	_, err := runTxValue(func(ctx context.Context) (totpregistration.TotpRegistration, error) {
		return repo.FindByUserIDForUpdate(ctx, userID)
	})
	if !errors.Is(err, totpregistration.ErrTotpRegistrationNotFound) {
		t.Errorf("error = %v, want ErrTotpRegistrationNotFound", err)
	}
}

func TestTotpRegistrationRepository_FindByUserIDForUpdate_LocksRowUntilTxEnds(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	saveRegistration(t, repo, startRegistration(t, userID, sessionID, time.Now()))

	runInTestTx(t, func(ctx context.Context) {
		if _, err := repo.FindByUserIDForUpdate(ctx, userID); err != nil {
			t.Fatalf("find for update: %v", err)
		}
		err := lockOutsideTx(
			"SELECT user_id FROM totp_registrations WHERE user_id = $1 FOR UPDATE NOWAIT", userID)
		if !isLockNotAvailable(err) {
			t.Errorf("expected the registration row to be locked, got %v", err)
		}
	})
}

func TestTotpRegistrationRepository_FindByUserIDForUpdate_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	saveRegistration(t, repo, startRegistration(t, userID, sessionID, time.Now()))

	if _, err := repo.FindByUserIDForUpdate(context.Background(), userID); err == nil {
		t.Error("expected an error outside a transaction")
	}
}

func TestTotpRegistrationRepository_DeleteByUserID_DeletesOnlyThatUsersRegistration(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	otherUserID, otherSessionID := createRegistrationTestSession(t)
	saveRegistration(t, repo, startRegistration(t, userID, sessionID, time.Now()))
	saveRegistration(t, repo, startRegistration(t, otherUserID, otherSessionID, time.Now()))

	inTx(t, func(ctx context.Context) error { return repo.DeleteByUserID(ctx, userID) })

	if n := countRegistrations(t, userID); n != 0 {
		t.Errorf("registrations of the user after delete = %d, want 0", n)
	}
	if n := countRegistrations(t, otherUserID); n != 1 {
		t.Errorf("registrations of the other user after delete = %d, want 1", n)
	}
}

func TestTotpRegistrationRepository_DeleteByUserID_NoRegistration_Succeeds(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, _ := createRegistrationTestSession(t)

	inTx(t, func(ctx context.Context) error { return repo.DeleteByUserID(ctx, userID) })
}

func TestTotpRegistrationRepository_DeleteByUserID_OutsideTx_ReturnsError(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	saveRegistration(t, repo, startRegistration(t, userID, sessionID, time.Now()))

	if err := repo.DeleteByUserID(context.Background(), userID); err == nil {
		t.Error("expected an error outside a transaction")
	}
	if n := countRegistrations(t, userID); n != 1 {
		t.Errorf("registrations after a delete outside a transaction = %d, want 1", n)
	}
}

// A registration lives only while the session that started it does
// (SPEC-016), so a password change that deletes the sessions also ends it.
func TestTotpRegistrationRepository_DeletingSession_CascadesToRegistration(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	saveRegistration(t, repo, startRegistration(t, userID, sessionID, time.Now()))
	if n := countRegistrations(t, userID); n != 1 {
		t.Fatalf("registrations before delete = %d, want 1", n)
	}

	if _, err := testPool.Exec(context.Background(), "DELETE FROM sessions WHERE id = $1", sessionID); err != nil {
		t.Fatalf("delete session: %v", err)
	}

	if n := countRegistrations(t, userID); n != 0 {
		t.Errorf("registrations after deleting the session = %d, want 0", n)
	}
}

func TestTotpRegistrationRepository_DeletingUser_CascadesToRegistration(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	saveRegistration(t, repo, startRegistration(t, userID, sessionID, time.Now()))
	if n := countRegistrations(t, userID); n != 1 {
		t.Fatalf("registrations before delete = %d, want 1", n)
	}

	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	if n := countRegistrations(t, userID); n != 0 {
		t.Errorf("registrations after deleting the user = %d, want 0", n)
	}
}

func TestTotpRegistrationTable_ExpiresAtNotAfterCreatedAt_RejectedByCheckConstraint(t *testing.T) {
	setupTest(t)
	now := time.Now()

	for _, expiresAt := range []time.Time{now, now.Add(-time.Second)} {
		// A fresh user per row, so that only the check constraint can reject it.
		userID, sessionID := createRegistrationTestSession(t)
		_, err := testPool.Exec(context.Background(),
			`INSERT INTO totp_registrations (user_id, encrypted_secret, key_version, session_id, expires_at, created_at)
			 VALUES ($1, '\x01', 1, $2, $3, $4)`,
			userID, sessionID, expiresAt, now)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("expires_at %v: expected check violation, got %v", expiresAt.Sub(now), err)
		}
	}
}

func TestTotpRegistrationTable_SecondRegistrationForSameUser_RejectedByPrimaryKey(t *testing.T) {
	setupTest(t)
	repo := newTotpRegistrationRepo()
	userID, sessionID := createRegistrationTestSession(t)
	saveRegistration(t, repo, startRegistration(t, userID, sessionID, time.Now()))
	now := time.Now()

	_, err := testPool.Exec(context.Background(),
		`INSERT INTO totp_registrations (user_id, encrypted_secret, key_version, session_id, expires_at, created_at)
		 VALUES ($1, '\x01', 1, $2, $3, $4)`,
		userID, sessionID, now.Add(time.Minute), now)
	assertUniqueViolation(t, err, "totp_registrations_pkey")
}

func TestTotpRegistrationTable_HasIndexes(t *testing.T) {
	setupTest(t)
	assertIndexDef(t, "totp_registrations", "idx_totp_registrations_expires_at", "CREATE INDEX %(expires_at)")
}

func TestTwoFactorPendingMigration_DownDropsTables(t *testing.T) {
	setupTest(t)
	assertMigrationDownDropsTables(t, twoFactorPendingMigrationVersion,
		[]string{"totp_registrations", "two_factor_challenges"})
}
