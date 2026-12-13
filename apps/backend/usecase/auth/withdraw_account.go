package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// WithdrawAccountInput carries the user as RequireAuth read it before the row
// lock; only its ID is used, since the row is locked and read again inside
// the transaction.
type WithdrawAccountInput struct {
	User    user.User
	Session session.Session
}

type WithdrawAccountCommand struct {
	userRepo    user.Repository
	sessionRepo session.Repository
	tx          usecase.TransactionManager
	clock       usecase.Clock
}

func NewWithdrawAccountCommand(
	ur user.Repository, sr session.Repository, tx usecase.TransactionManager, clock usecase.Clock,
) *WithdrawAccountCommand {
	return &WithdrawAccountCommand{userRepo: ur, sessionRepo: sr, tx: tx, clock: clock}
}

// Execute deletes the user, and through ON DELETE CASCADE everything the
// account owns, in one transaction (SPEC-014).
func (c *WithdrawAccountCommand) Execute(ctx context.Context, in WithdrawAccountInput) error {
	if !in.Session.IsReauthenticated(c.clock.Now()) {
		return fmt.Errorf("check session %s: %w", in.Session.ID(), ErrReauthRequired)
	}

	return c.tx.RunInTx(ctx, func(ctx context.Context) error {
		if _, err := c.userRepo.FindByIDForUpdate(ctx, in.User.ID()); err != nil {
			// A withdrawal on another device committed first; answering it as
			// withdrawn keeps the request idempotent (SPEC-014).
			if errors.Is(err, user.ErrUserNotFound) {
				return nil
			}
			return fmt.Errorf("lock user: %w", err)
		}
		// A password change or setup on another device deletes this session under
		// the same lock, and the request is then answered as signed out (SPEC-014).
		exists, err := c.sessionRepo.ExistsByID(ctx, in.Session.ID())
		if err != nil {
			return fmt.Errorf("check session: %w", err)
		}
		if !exists {
			return fmt.Errorf("check session %s: %w", in.Session.ID(), session.ErrSessionNotFound)
		}
		if err := c.userRepo.Delete(ctx, in.User.ID()); err != nil {
			return fmt.Errorf("delete user: %w", err)
		}
		return nil
	})
}
