package sso

import (
	"context"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

// UnlinkIdentityInput carries the session of the request and its user as they
// were read before the row lock.
type UnlinkIdentityInput struct {
	User     user.User
	Session  session.Session
	Provider string
}

type UnlinkIdentityCommand struct {
	registry     *IdentityProviderRegistry
	userRepo     user.Repository
	sessionRepo  session.Repository
	identityRepo useridentity.Repository
	tx           usecase.TransactionManager
	clock        usecase.Clock
}

func NewUnlinkIdentityCommand(
	registry *IdentityProviderRegistry,
	ur user.Repository,
	sr session.Repository,
	ir useridentity.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) *UnlinkIdentityCommand {
	return &UnlinkIdentityCommand{
		registry: registry, userRepo: ur, sessionRepo: sr, identityRepo: ir, tx: tx, clock: clock,
	}
}

// Execute checks the reauthentication before the provider, in the order
// SPEC-014 fixes for this endpoint.
func (c *UnlinkIdentityCommand) Execute(ctx context.Context, in UnlinkIdentityInput) error {
	if !in.Session.IsReauthenticated(c.clock.Now()) {
		return fmt.Errorf("check session %s: %w", in.Session.ID(), authuc.ErrReauthRequired)
	}
	if !c.registry.Has(in.Provider) {
		return fmt.Errorf("%w: %q", ErrUnknownIdentityProvider, in.Provider)
	}
	return c.tx.RunInTx(ctx, func(ctx context.Context) error {
		current, err := c.userRepo.FindByIDForUpdate(ctx, in.User.ID())
		if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		// A password change or setup that committed first deleted the other
		// sessions under this lock, so the request is answered as signed out
		// rather than unlinking (SPEC-014).
		exists, err := c.sessionRepo.ExistsByID(ctx, in.Session.ID())
		if err != nil {
			return fmt.Errorf("check session: %w", err)
		}
		if !exists {
			return fmt.Errorf("check session %s: %w", in.Session.ID(), session.ErrSessionNotFound)
		}
		if !current.HasPassword() {
			return fmt.Errorf("unlink %q from user %s: %w", in.Provider, current.ID(), useridentity.ErrPasswordRequiredForUnlink)
		}
		if err := c.identityRepo.DeleteByUserIDAndProvider(ctx, current.ID(), in.Provider); err != nil {
			return fmt.Errorf("delete identity: %w", err)
		}
		return nil
	})
}
