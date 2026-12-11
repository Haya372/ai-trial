//go:build integration

package repository_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func TestAccountQueryRepository_FindByUserID_unknownUser_returnsErrUserNotFound(t *testing.T) {
	setupTest(t)
	repo := repository.NewAccountQueryRepository(testPool, testTracerProvider)

	if _, err := repo.FindByUserID(t.Context(), uuid.New()); !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("error = %v, want ErrUserNotFound", err)
	}
}
