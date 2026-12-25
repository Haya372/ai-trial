package auth

import (
	"context"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// SetupPasswordInput carries the session of the request and its user as they
// were read before the row lock.
type SetupPasswordInput struct {
	User        user.User
	Session     session.Session
	NewPassword string
}

type SetupPasswordCommand struct {
	userRepo      user.Repository
	sessionRepo   session.Repository
	changeRepo    emailchangerequest.Repository
	challengeRepo twofactorchallenge.Repository
	tx            usecase.TransactionManager
	clock         usecase.Clock
}

func NewSetupPasswordCommand(
	ur user.Repository,
	sr session.Repository,
	cr emailchangerequest.Repository,
	chr twofactorchallenge.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) *SetupPasswordCommand {
	return &SetupPasswordCommand{
		userRepo: ur, sessionRepo: sr, changeRepo: cr, challengeRepo: chr, tx: tx, clock: clock,
	}
}

// Execute judges the reauthentication before the password, so an expired
// session is told to reauthenticate whatever it sent (SPEC-014).
func (c *SetupPasswordCommand) Execute(ctx context.Context, in SetupPasswordInput) error {
	if !in.Session.IsReauthenticated(c.clock.Now()) {
		return fmt.Errorf("check session %s: %w", in.Session.ID(), ErrReauthRequired)
	}
	if err := user.ValidatePassword(in.NewPassword); err != nil {
		return &domain.ValidationError{Details: []domain.ValidationDetail{toValidationDetail(fieldNewPassword, err)}}
	}

	// The locked row is checked again below; this check only saves bcrypt
	// for a tab that has not reloaded since the password was set.
	if in.User.HasPassword() {
		return fmt.Errorf("set password: %w", user.ErrPasswordAlreadySet)
	}

	// bcrypt runs before the row lock so the lock is held only briefly.
	password, err := user.NewPassword(in.NewPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	return c.tx.RunInTx(ctx, func(ctx context.Context) error {
		return c.setup(ctx, in, password)
	})
}

func (c *SetupPasswordCommand) setup(ctx context.Context, in SetupPasswordInput, password user.Password) error {
	current, err := c.userRepo.FindByIDForUpdate(ctx, in.User.ID())
	if err != nil {
		return fmt.Errorf("lock user: %w", err)
	}
	// A concurrent setup or change that committed first deleted the other
	// sessions under this lock, so the request is answered as signed out
	// rather than as a password already set (SPEC-014).
	exists, err := c.sessionRepo.ExistsByID(ctx, in.Session.ID())
	if err != nil {
		return fmt.Errorf("check session: %w", err)
	}
	if !exists {
		return fmt.Errorf("check session %s: %w", in.Session.ID(), session.ErrSessionNotFound)
	}
	updated, err := current.SetPassword(password)
	if err != nil {
		return fmt.Errorf("set password: %w", err)
	}
	if err := c.userRepo.Update(ctx, updated); err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	if err := c.sessionRepo.DeleteOthersByUserID(ctx, current.ID(), in.Session.ID()); err != nil {
		return fmt.Errorf("delete other sessions: %w", err)
	}
	if err := c.changeRepo.DeleteByUserID(ctx, current.ID()); err != nil {
		return fmt.Errorf("delete email change request: %w", err)
	}
	// SPEC-016 clears pending second login steps on every password update,
	// setup included, the same as change and reset.
	if err := c.challengeRepo.DeleteByUserID(ctx, current.ID()); err != nil {
		return fmt.Errorf("delete two-factor challenges: %w", err)
	}
	return nil
}
