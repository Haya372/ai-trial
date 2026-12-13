//go:build integration

package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

const (
	userIdentitiesMigrationVersion = 15

	idProvider      = "mock"
	idOtherProvider = "other"
	idSubject       = "sub-1"
	idOtherSubject  = "sub-2"
)

func createIdentityTestUser(t *testing.T) user.User {
	t.Helper()
	return createLockTestUser(t, repository.NewUserRepository(testPool, testTracerProvider))
}

// newTestIdentity truncates CreatedAt to microseconds, the precision of
// TIMESTAMPTZ, so restored values compare equal.
func newTestIdentity(t *testing.T, userID uuid.UUID, provider, subject string) useridentity.UserIdentity {
	t.Helper()
	i, err := useridentity.New(userID, provider, subject, time.Now().Truncate(time.Microsecond))
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	return i
}

func assertSameIdentity(t *testing.T, got, want useridentity.UserIdentity) {
	t.Helper()
	if got.ID() != want.ID() || got.UserID() != want.UserID() || got.Provider() != want.Provider() ||
		got.Subject() != want.Subject() || !got.CreatedAt().Equal(want.CreatedAt()) {
		t.Errorf("identity mismatch: got {%v %v %q %q %v}, want {%v %v %q %q %v}",
			got.ID(), got.UserID(), got.Provider(), got.Subject(), got.CreatedAt(),
			want.ID(), want.UserID(), want.Provider(), want.Subject(), want.CreatedAt())
	}
}

func TestUserIdentityRepository_Create_ThenFindByProviderSubject_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)
	want := newTestIdentity(t, u.ID(), idProvider, idSubject)

	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, want)
	})

	got, err := repo.FindByProviderSubject(context.Background(), idProvider, idSubject)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertSameIdentity(t, got, want)
}

func TestUserIdentityRepository_Create_ThenFindByUserIDAndProvider_RestoresAllFields(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)
	want := newTestIdentity(t, u.ID(), idProvider, idSubject)

	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, want)
	})

	got, err := repo.FindByUserIDAndProvider(context.Background(), u.ID(), idProvider)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	assertSameIdentity(t, got, want)
}

func TestUserIdentityRepository_FindByProviderSubject_MatchesBothColumns(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)
	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, newTestIdentity(t, u.ID(), idProvider, idSubject))
	})

	tests := []struct {
		name     string
		provider string
		subject  string
	}{
		{name: "other subject at the same provider", provider: idProvider, subject: idOtherSubject},
		{name: "same subject at another provider", provider: idOtherProvider, subject: idSubject},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := repo.FindByProviderSubject(context.Background(), tt.provider, tt.subject)
			if !errors.Is(err, useridentity.ErrUserIdentityNotFound) {
				t.Errorf("err = %v, want ErrUserIdentityNotFound", err)
			}
		})
	}
}

func TestUserIdentityRepository_FindByUserIDAndProvider_MatchesBothColumns(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)
	other := createIdentityTestUser(t)
	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, newTestIdentity(t, u.ID(), idProvider, idSubject))
	})

	tests := []struct {
		name     string
		userID   uuid.UUID
		provider string
	}{
		{name: "other user at the same provider", userID: other.ID(), provider: idProvider},
		{name: "same user at another provider", userID: u.ID(), provider: idOtherProvider},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := repo.FindByUserIDAndProvider(context.Background(), tt.userID, tt.provider)
			if !errors.Is(err, useridentity.ErrUserIdentityNotFound) {
				t.Errorf("err = %v, want ErrUserIdentityNotFound", err)
			}
		})
	}
}

func TestUserIdentityRepository_Create_RejectsDuplicateLinks(t *testing.T) {
	tests := []struct {
		name string
		// second builds the identity created after mock/sub-1 is linked to first.
		second func(t *testing.T, first, other user.User) useridentity.UserIdentity
	}{
		{
			name: "IdP account already linked to another account",
			second: func(t *testing.T, _, other user.User) useridentity.UserIdentity {
				t.Helper()
				return newTestIdentity(t, other.ID(), idProvider, idSubject)
			},
		},
		{
			name: "account already linked to another IdP account at the same IdP",
			second: func(t *testing.T, first, _ user.User) useridentity.UserIdentity {
				t.Helper()
				return newTestIdentity(t, first.ID(), idProvider, idOtherSubject)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTest(t)
			repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
			first := createIdentityTestUser(t)
			other := createIdentityTestUser(t)
			inTx(t, func(ctx context.Context) error {
				return repo.Create(ctx, newTestIdentity(t, first.ID(), idProvider, idSubject))
			})

			err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
				return repo.Create(ctx, tt.second(t, first, other))
			})

			if !errors.Is(err, useridentity.ErrIdentityAlreadyLinked) {
				t.Errorf("err = %v, want ErrIdentityAlreadyLinked", err)
			}
		})
	}
}

func TestUserIdentityRepository_Create_AllowsSameSubjectAtAnotherProvider(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)
	other := createIdentityTestUser(t)
	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, newTestIdentity(t, u.ID(), idProvider, idSubject))
	})

	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, newTestIdentity(t, other.ID(), idOtherProvider, idSubject))
	})
}

func TestUserIdentityRepository_Create_DuplicateIDIsNotAlreadyLinked(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)
	other := createIdentityTestUser(t)
	first := newTestIdentity(t, u.ID(), idProvider, idSubject)
	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, first)
	})
	sameID := useridentity.Restore(useridentity.RestoreParams{
		ID: first.ID(), UserID: other.ID(), Provider: idOtherProvider, Subject: idOtherSubject, CreatedAt: first.CreatedAt(),
	})

	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.Create(ctx, sameID)
	})

	assertUniqueViolation(t, err, "user_identities_pkey")
	if errors.Is(err, useridentity.ErrIdentityAlreadyLinked) {
		t.Error("a primary key collision must not be reported as ErrIdentityAlreadyLinked")
	}
}

func TestUserIdentityRepository_DeletingUserDeletesIdentities(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)
	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, newTestIdentity(t, u.ID(), idProvider, idSubject))
	})
	if _, err := repo.FindByProviderSubject(context.Background(), idProvider, idSubject); err != nil {
		t.Fatalf("find before deleting the user: %v", err)
	}

	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID()); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	_, err := repo.FindByProviderSubject(context.Background(), idProvider, idSubject)
	if !errors.Is(err, useridentity.ErrUserIdentityNotFound) {
		t.Errorf("err = %v, want ErrUserIdentityNotFound", err)
	}
}

func userIdentitiesTableExists(t *testing.T) bool {
	t.Helper()
	var exists bool
	if err := testPool.QueryRow(context.Background(),
		"SELECT to_regclass('public.user_identities') IS NOT NULL").Scan(&exists); err != nil {
		t.Fatalf("select to_regclass: %v", err)
	}
	return exists
}

func TestUserIdentitiesMigration_DownDropsTable(t *testing.T) {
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
		if !userIdentitiesTableExists(t) {
			t.Error("expected migrate up to recreate user_identities")
		}
	})

	if err := mg.Migrate(userIdentitiesMigrationVersion - 1); err != nil {
		t.Fatalf("migrate down: %v", err)
	}

	if userIdentitiesTableExists(t) {
		t.Error("expected user_identities to be dropped after down")
	}
}

func TestUserIdentityRepository_DeleteByUserIDAndProvider_DeletesOnlyThatIdentity(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)
	other := createIdentityTestUser(t)
	target := newTestIdentity(t, u.ID(), idProvider, idSubject)
	sameUserOtherProvider := newTestIdentity(t, u.ID(), idOtherProvider, idSubject)
	otherUserSameProvider := newTestIdentity(t, other.ID(), idProvider, idOtherSubject)
	inTx(t, func(ctx context.Context) error {
		for _, i := range []useridentity.UserIdentity{target, sameUserOtherProvider, otherUserSameProvider} {
			if err := repo.Create(ctx, i); err != nil {
				return err
			}
		}
		return nil
	})

	inTx(t, func(ctx context.Context) error {
		return repo.DeleteByUserIDAndProvider(ctx, u.ID(), idProvider)
	})

	if _, err := repo.FindByUserIDAndProvider(context.Background(), u.ID(), idProvider); !errors.Is(
		err, useridentity.ErrUserIdentityNotFound) {
		t.Errorf("deleted identity: err = %v, want ErrUserIdentityNotFound", err)
	}
	for _, want := range []useridentity.UserIdentity{sameUserOtherProvider, otherUserSameProvider} {
		got, err := repo.FindByUserIDAndProvider(context.Background(), want.UserID(), want.Provider())
		if err != nil {
			t.Fatalf("find kept identity: %v", err)
		}
		assertSameIdentity(t, got, want)
	}
}

// An unlink from a tab that has not reloaded since another tab unlinked the
// same IdP must still succeed (SPEC-014).
func TestUserIdentityRepository_DeleteByUserIDAndProvider_NoIdentityIsNotAnError(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)

	inTx(t, func(ctx context.Context) error {
		return repo.DeleteByUserIDAndProvider(ctx, u.ID(), idProvider)
	})
}

func TestUserIdentityRepository_DeleteByUserIDAndProvider_OutsideTx_ReturnsErrorAndKeepsIdentity(t *testing.T) {
	setupTest(t)
	repo := repository.NewUserIdentityRepository(testPool, testTracerProvider)
	u := createIdentityTestUser(t)
	inTx(t, func(ctx context.Context) error {
		return repo.Create(ctx, newTestIdentity(t, u.ID(), idProvider, idSubject))
	})

	if err := repo.DeleteByUserIDAndProvider(context.Background(), u.ID(), idProvider); err == nil {
		t.Error("expected an error outside a transaction")
	}
	if _, err := repo.FindByUserIDAndProvider(context.Background(), u.ID(), idProvider); err != nil {
		t.Errorf("expected the identity kept: %v", err)
	}
}
