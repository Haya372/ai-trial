//go:build integration

package repository_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

const twoFactorCredentialsMigrationVersion = 21

var testHasher = twofactortest.Hasher{Current: 1}

func newTwoFactorRepo() twofactorcredential.Repository {
	return repository.NewTwoFactorCredentialRepository(testPool, testTracerProvider)
}

func createTwoFactorTestUserID(t *testing.T) uuid.UUID {
	t.Helper()
	return createLockTestUser(t, repository.NewUserRepository(testPool, testTracerProvider)).ID()
}

// enableTwoFactor truncates the time to microseconds, the precision of
// TIMESTAMPTZ, so restored values compare equal.
func enableTwoFactor(t *testing.T, userID uuid.UUID, lastUsed int64) twofactorcredential.TwoFactorCredential {
	t.Helper()
	secret, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	enc, version, err := twofactortest.Cipher{Current: 1}.Encrypt(userID, secret)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	c, _, err := twofactorcredential.Enable(twofactorcredential.EnableParams{
		UserID:           userID,
		EncryptedSecret:  enc,
		KeyVersion:       version,
		LastUsedTimeStep: lastUsed,
		Now:              time.Now().Truncate(time.Microsecond),
	}, testHasher)
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	return c
}

func createTwoFactor(
	t *testing.T,
	repo twofactorcredential.Repository,
	userID uuid.UUID,
) twofactorcredential.TwoFactorCredential {
	t.Helper()
	c := enableTwoFactor(t, userID, 100)
	if err := runTx(func(ctx context.Context) error { return repo.Create(ctx, c) }); err != nil {
		t.Fatalf("create: %v", err)
	}
	return c
}

func countTwoFactorRows(t *testing.T, table string, userID uuid.UUID) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM "+table+" WHERE user_id = $1", userID).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// requireStoredTwoFactorRows fails unless both tables hold the user's rows,
// so a later "deleted" assertion cannot pass because nothing was stored.
func requireStoredTwoFactorRows(t *testing.T, userID uuid.UUID) {
	t.Helper()
	if n := countTwoFactorRows(t, "user_totp_credentials", userID); n != 1 {
		t.Fatalf("user_totp_credentials rows before delete = %d, want 1", n)
	}
	if n := countTwoFactorRows(t, "user_recovery_codes", userID); n != twofactorcredential.RecoveryCodeCount {
		t.Fatalf("user_recovery_codes rows before delete = %d, want %d", n, twofactorcredential.RecoveryCodeCount)
	}
}

func assertSameCredential(t *testing.T, got, want twofactorcredential.TwoFactorCredential) {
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
	if got.LastUsedTimeStep() != want.LastUsedTimeStep() {
		t.Errorf("LastUsedTimeStep = %d, want %d", got.LastUsedTimeStep(), want.LastUsedTimeStep())
	}
	if !got.EnabledAt().Equal(want.EnabledAt()) {
		t.Errorf("EnabledAt = %v, want %v", got.EnabledAt(), want.EnabledAt())
	}
	if !got.CreatedAt().Equal(want.CreatedAt()) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt(), want.CreatedAt())
	}
	assertSameRecoveryCodes(t, got.RecoveryCodes(), want.RecoveryCodes())
}

func assertSameRecoveryCodes(t *testing.T, got, want []twofactorcredential.RecoveryCode) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len(RecoveryCodes) = %d, want %d", len(got), len(want))
	}
	wantByHash := make(map[string]twofactorcredential.RecoveryCode, len(want))
	for _, rc := range want {
		wantByHash[rc.Hash().String()] = rc
	}
	for _, rc := range got {
		w, ok := wantByHash[rc.Hash().String()]
		if !ok {
			t.Errorf("unexpected recovery code hash %s", rc.Hash())
			continue
		}
		if rc.KeyVersion() != w.KeyVersion() || !rc.CreatedAt().Equal(w.CreatedAt()) {
			t.Errorf("recovery code %s = {%d %v}, want {%d %v}",
				rc.Hash(), rc.KeyVersion(), rc.CreatedAt(), w.KeyVersion(), w.CreatedAt())
		}
	}
}

func TestTwoFactorCredentialRepository_Create_ThenFindByUserID_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	want := createTwoFactor(t, repo, createTwoFactorTestUserID(t))

	got, err := repo.FindByUserID(context.Background(), want.UserID())
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertSameCredential(t, got, want)
}

func TestTwoFactorCredentialRepository_FindByUserIDForUpdate_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	want := createTwoFactor(t, repo, createTwoFactorTestUserID(t))

	got := inTxValue(t, func(ctx context.Context) (twofactorcredential.TwoFactorCredential, error) {
		return repo.FindByUserIDForUpdate(ctx, want.UserID())
	})
	assertSameCredential(t, got, want)
}

// Every recovery code can be used up, which leaves the credential with none
// (SPEC-016).
func TestTwoFactorCredentialRepository_Find_NoRecoveryCodesLeft_RestoresWithNone(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	c := createTwoFactor(t, repo, createTwoFactorTestUserID(t))
	if _, err := testPool.Exec(context.Background(),
		"DELETE FROM user_recovery_codes WHERE user_id = $1", c.UserID()); err != nil {
		t.Fatalf("delete recovery codes: %v", err)
	}

	got, err := repo.FindByUserID(context.Background(), c.UserID())
	if err != nil {
		t.Fatalf("FindByUserID: %v", err)
	}
	if n := len(got.RecoveryCodes()); n != 0 {
		t.Errorf("FindByUserID recovery codes = %d, want 0", n)
	}
	locked := inTxValue(t, func(ctx context.Context) (twofactorcredential.TwoFactorCredential, error) {
		return repo.FindByUserIDForUpdate(ctx, c.UserID())
	})
	if n := len(locked.RecoveryCodes()); n != 0 {
		t.Errorf("FindByUserIDForUpdate recovery codes = %d, want 0", n)
	}
	if locked.UserID() != c.UserID() {
		t.Errorf("FindByUserIDForUpdate UserID = %v, want %v", locked.UserID(), c.UserID())
	}
}

func TestTwoFactorCredentialRepository_Find_NotEnabled_ReturnsErrTwoFactorNotEnabled(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	userID := createTwoFactorTestUserID(t)

	_, err := repo.FindByUserID(context.Background(), userID)
	if !errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled) {
		t.Errorf("FindByUserID error = %v, want ErrTwoFactorNotEnabled", err)
	}
	_, err = runTxValue(func(ctx context.Context) (twofactorcredential.TwoFactorCredential, error) {
		return repo.FindByUserIDForUpdate(ctx, userID)
	})
	if !errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled) {
		t.Errorf("FindByUserIDForUpdate error = %v, want ErrTwoFactorNotEnabled", err)
	}
}

// A caller that waited for the lock must see the recovery codes the lock
// holder committed, or a just-reissued code would be rejected.
func TestTwoFactorCredentialRepository_FindByUserIDForUpdate_AfterWaiting_SeesCommittedRecoveryCodes(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	c := createTwoFactor(t, repo, createTwoFactorTestUserID(t))
	reissued, _, err := c.ReissueRecoveryCodes(testHasher, time.Now().Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("reissue: %v", err)
	}

	locked := make(chan struct{})
	release := make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	// Registered after setupTest, so it runs before the TRUNCATE cleanup.
	t.Cleanup(releaseOnce)
	done := make(chan error, 1)
	go func() {
		done <- runTx(func(ctx context.Context) error {
			if _, err := repo.FindByUserIDForUpdate(ctx, c.UserID()); err != nil {
				return err
			}
			if err := repo.ReplaceRecoveryCodes(ctx, reissued); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	select {
	case <-locked:
	case err := <-done:
		t.Fatalf("first tx ended before reissuing: %v", err)
	}

	type result struct {
		c   twofactorcredential.TwoFactorCredential
		err error
	}
	second := make(chan result, 1)
	go func() {
		got, err := runTxValue(func(ctx context.Context) (twofactorcredential.TwoFactorCredential, error) {
			return repo.FindByUserIDForUpdate(ctx, c.UserID())
		})
		second <- result{got, err}
	}()
	// Let the second statement start and wait on the lock before the first
	// transaction commits, so its snapshot predates the reissue.
	select {
	case r := <-second:
		t.Fatalf("second FindByUserIDForUpdate returned while the row was locked: %v", r.err)
	case <-time.After(200 * time.Millisecond):
	}
	releaseOnce()
	if err := <-done; err != nil {
		t.Fatalf("first tx: %v", err)
	}
	r := <-second
	if r.err != nil {
		t.Fatalf("second tx: %v", r.err)
	}
	assertSameRecoveryCodes(t, r.c.RecoveryCodes(), reissued.RecoveryCodes())
}

func TestTwoFactorCredentialRepository_FindByUserIDForUpdate_BlocksConcurrentLock(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	c := createTwoFactor(t, repo, createTwoFactorTestUserID(t))

	locked := make(chan struct{})
	release := make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	// Registered after setupTest, so it runs before the TRUNCATE cleanup,
	// which would otherwise wait on the lock the first tx still holds when
	// the test fails early.
	t.Cleanup(releaseOnce)
	done := make(chan error, 1)
	go func() {
		done <- runTx(func(ctx context.Context) error {
			if _, err := repo.FindByUserIDForUpdate(ctx, c.UserID()); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	select {
	case <-locked:
	case err := <-done:
		t.Fatalf("first tx ended before locking: %v", err)
	}

	second := make(chan error, 1)
	go func() {
		second <- runTx(func(ctx context.Context) error {
			_, err := repo.FindByUserIDForUpdate(ctx, c.UserID())
			return err
		})
	}()
	select {
	case err := <-second:
		t.Fatalf("second FindByUserIDForUpdate returned while the row was locked: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	releaseOnce()
	if err := <-done; err != nil {
		t.Fatalf("first tx: %v", err)
	}
	if err := <-second; err != nil {
		t.Fatalf("second tx: %v", err)
	}
}

func TestTwoFactorCredentialRepository_Create_AlreadyEnabled_ReturnsErrTwoFactorAlreadyEnabled(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	userID := createTwoFactorTestUserID(t)
	createTwoFactor(t, repo, userID)

	err := runTx(func(ctx context.Context) error {
		return repo.Create(ctx, enableTwoFactor(t, userID, 0))
	})
	if !errors.Is(err, twofactorcredential.ErrTwoFactorAlreadyEnabled) {
		t.Errorf("Create error = %v, want ErrTwoFactorAlreadyEnabled", err)
	}
	if n := countTwoFactorRows(t, "user_recovery_codes", userID); n != twofactorcredential.RecoveryCodeCount {
		t.Errorf("recovery codes = %d, want the first %d only", n, twofactorcredential.RecoveryCodeCount)
	}
}

func TestTwoFactorCredentialRepository_UpdateVerification_SavesStepSecretAndVersion(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	userID := createTwoFactorTestUserID(t)
	c := createTwoFactor(t, repo, userID)

	secret, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	enc, version, err := twofactortest.Cipher{Current: 2}.Encrypt(userID, secret)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	updated, err := twofactorcredential.Restore(twofactorcredential.RestoreParams{
		UserID:           userID,
		EncryptedSecret:  enc,
		KeyVersion:       version,
		LastUsedTimeStep: 12345,
		EnabledAt:        c.EnabledAt(),
		CreatedAt:        c.CreatedAt(),
		RecoveryCodes:    c.RecoveryCodes(),
	})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	inTx(t, func(ctx context.Context) error { return repo.UpdateVerification(ctx, updated) })

	got, err := repo.FindByUserID(context.Background(), userID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertSameCredential(t, got, updated)
}

func TestTwoFactorCredentialRepository_UpdateVerification_NotEnabled_ReturnsErrTwoFactorNotEnabled(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	c := enableTwoFactor(t, createTwoFactorTestUserID(t), 0)

	err := runTx(func(ctx context.Context) error { return repo.UpdateVerification(ctx, c) })
	if !errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled) {
		t.Errorf("UpdateVerification error = %v, want ErrTwoFactorNotEnabled", err)
	}
}

func TestTwoFactorCredentialRepository_ReplaceRecoveryCodes_ReplacesAllCodes(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	userID := createTwoFactorTestUserID(t)
	other := createTwoFactor(t, repo, createTwoFactorTestUserID(t))
	c := createTwoFactor(t, repo, userID)

	reissued, _, err := c.ReissueRecoveryCodes(twofactortest.Hasher{Current: 2}, time.Now().Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("reissue: %v", err)
	}
	inTx(t, func(ctx context.Context) error { return repo.ReplaceRecoveryCodes(ctx, reissued) })

	got, err := repo.FindByUserID(context.Background(), userID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertSameRecoveryCodes(t, got.RecoveryCodes(), reissued.RecoveryCodes())
	gotOther, err := repo.FindByUserID(context.Background(), other.UserID())
	if err != nil {
		t.Fatalf("find other: %v", err)
	}
	assertSameRecoveryCodes(t, gotOther.RecoveryCodes(), other.RecoveryCodes())
}

func TestTwoFactorCredentialRepository_DeleteRecoveryCode_DeletesOnlyThatCode(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	userID := createTwoFactorTestUserID(t)
	c := createTwoFactor(t, repo, userID)
	consumed := c.RecoveryCodes()[3]

	inTx(t, func(ctx context.Context) error { return repo.DeleteRecoveryCode(ctx, userID, consumed) })

	n, err := repo.CountRecoveryCodes(context.Background(), userID)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != twofactorcredential.RecoveryCodeCount-1 {
		t.Errorf("CountRecoveryCodes = %d, want %d", n, twofactorcredential.RecoveryCodeCount-1)
	}
	got, err := repo.FindByUserID(context.Background(), userID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	for _, rc := range got.RecoveryCodes() {
		if rc.Hash() == consumed.Hash() {
			t.Error("consumed recovery code is still stored")
		}
	}
}

func TestTwoFactorCredentialRepository_DeleteRecoveryCode_AlreadyDeleted_ReturnsErrRecoveryCodeMismatch(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	userID := createTwoFactorTestUserID(t)
	consumed := createTwoFactor(t, repo, userID).RecoveryCodes()[0]
	inTx(t, func(ctx context.Context) error { return repo.DeleteRecoveryCode(ctx, userID, consumed) })

	err := runTx(func(ctx context.Context) error { return repo.DeleteRecoveryCode(ctx, userID, consumed) })
	if !errors.Is(err, twofactorcredential.ErrRecoveryCodeMismatch) {
		t.Errorf("DeleteRecoveryCode error = %v, want ErrRecoveryCodeMismatch", err)
	}
}

func TestTwoFactorCredentialRepository_CountRecoveryCodes_NotEnabled_ReturnsZero(t *testing.T) {
	setupTest(t)
	n, err := newTwoFactorRepo().CountRecoveryCodes(context.Background(), createTwoFactorTestUserID(t))
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Errorf("CountRecoveryCodes = %d, want 0", n)
	}
}

func TestTwoFactorCredentialRepository_DeleteByUserID_DeletesOnlyThatUser(t *testing.T) {
	setupTest(t)
	repo := newTwoFactorRepo()
	userID := createTwoFactorTestUserID(t)
	otherID := createTwoFactorTestUserID(t)
	createTwoFactor(t, repo, userID)
	createTwoFactor(t, repo, otherID)
	requireStoredTwoFactorRows(t, userID)

	inTx(t, func(ctx context.Context) error { return repo.DeleteByUserID(ctx, userID) })

	if n := countTwoFactorRows(t, "user_totp_credentials", userID); n != 0 {
		t.Errorf("user_totp_credentials rows = %d, want 0", n)
	}
	if n := countTwoFactorRows(t, "user_recovery_codes", userID); n != 0 {
		t.Errorf("user_recovery_codes rows = %d, want 0", n)
	}
	if n := countTwoFactorRows(t, "user_totp_credentials", otherID); n != 1 {
		t.Errorf("other user's user_totp_credentials rows = %d, want 1", n)
	}
	if n := countTwoFactorRows(t, "user_recovery_codes", otherID); n != twofactorcredential.RecoveryCodeCount {
		t.Errorf("other user's user_recovery_codes rows = %d, want %d", n, twofactorcredential.RecoveryCodeCount)
	}
}

func TestTwoFactorCredentialRepository_DeletingUser_CascadesToBothTables(t *testing.T) {
	setupTest(t)
	userID := createTwoFactorTestUserID(t)
	createTwoFactor(t, newTwoFactorRepo(), userID)
	requireStoredTwoFactorRows(t, userID)

	inTx(t, func(ctx context.Context) error {
		return repository.NewUserRepository(testPool, testTracerProvider).Delete(ctx, userID)
	})

	if n := countTwoFactorRows(t, "user_totp_credentials", userID); n != 0 {
		t.Errorf("user_totp_credentials rows = %d, want 0", n)
	}
	if n := countTwoFactorRows(t, "user_recovery_codes", userID); n != 0 {
		t.Errorf("user_recovery_codes rows = %d, want 0", n)
	}
}

func TestUserTotpCredentialsTable_NegativeLastUsedTimeStep_RejectedByCheck(t *testing.T) {
	setupTest(t)
	userID := createTwoFactorTestUserID(t)

	_, err := testPool.Exec(context.Background(),
		`INSERT INTO user_totp_credentials (user_id, encrypted_secret, key_version, last_used_time_step, enabled_at)
		 VALUES ($1, '\x01', 1, -1, NOW())`, userID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("insert error = %v, want check violation (23514)", err)
	}
}

func TestUserRecoveryCodesTable_DuplicateCodeHashPerUser_RejectedByUniqueIndex(t *testing.T) {
	setupTest(t)
	userID := createTwoFactorTestUserID(t)
	otherID := createTwoFactorTestUserID(t)
	const insert = `INSERT INTO user_recovery_codes (user_id, code_hash, key_version) VALUES ($1, 'same', 1)`

	if _, err := testPool.Exec(context.Background(), insert, userID); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if _, err := testPool.Exec(context.Background(), insert, otherID); err != nil {
		t.Errorf("same hash for another user: %v, want accepted", err)
	}
	_, err := testPool.Exec(context.Background(), insert, userID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" ||
		pgErr.ConstraintName != "idx_user_recovery_codes_user_id_code_hash" {
		t.Errorf("duplicate insert error = %v, want unique violation of idx_user_recovery_codes_user_id_code_hash", err)
	}
}

func TestTwoFactorCredentialsMigration_DownDropsTables(t *testing.T) {
	setupTest(t)
	tables := []string{"user_totp_credentials", "user_recovery_codes"}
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

	if err := mg.Migrate(twoFactorCredentialsMigrationVersion - 1); err != nil {
		t.Fatalf("migrate down: %v", err)
	}

	for _, table := range tables {
		if tableExists(t, table) {
			t.Errorf("expected %s to be dropped after down", table)
		}
	}
}
