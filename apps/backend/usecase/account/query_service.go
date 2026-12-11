package account

import (
	"context"

	"github.com/google/uuid"
)

type QueryService interface {
	// FindByUserID returns user.ErrUserNotFound if the user is gone.
	FindByUserID(ctx context.Context, userID uuid.UUID) (AccountReadModel, error)
}
