package auth

import (
	"context"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// ReauthenticatePasswordInput carries the session of the request and its
// user as they were read before the row lock.
type ReauthenticatePasswordInput struct {
	User     user.User
	Session  session.Session
	Password string
}

type ReauthenticatePasswordCommand struct {
	userRepo    user.Repository
	sessionRepo session.Repository
	tx          usecase.TransactionManager
	clock       usecase.Clock
	failures    loginFailureRecorder
}

func NewReauthenticatePasswordCommand(
	ur user.Repository,
	sr session.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin WebAppOrigin,
) *ReauthenticatePasswordCommand {
	return &ReauthenticatePasswordCommand{
		userRepo: ur, sessionRepo: sr, tx: tx, clock: clock,
		failures: loginFailureRecorder{userRepo: ur, notificationRepo: nr, templates: templates, origin: origin},
	}
}

// Execute marks the session as reauthenticated if the password is right.
func (c *ReauthenticatePasswordCommand) Execute(ctx context.Context, in ReauthenticatePasswordInput) error {
	if in.Password == "" {
		return &domain.ValidationError{}
	}

	// bcrypt runs before the row lock so the lock is held only briefly, and
	// before the passwordless check so that both take as long (SPEC-014).
	matchErr := in.User.ComparePasswordOnce(in.Password)
	if !in.User.HasPassword() {
		return fmt.Errorf("compare password: %w", user.ErrPasswordNotSet)
	}

	// A rejection is kept out of RunInTx's result because it must commit the
	// counted failure.
	var rejection error
	if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		var txErr error
		rejection, txErr = c.judge(ctx, in, matchErr)
		return txErr
	}); err != nil {
		return err
	}
	return rejection
}

// judge decides on the row it locks, so concurrent attempts on the same
// account serialize.
func (c *ReauthenticatePasswordCommand) judge(
	ctx context.Context, in ReauthenticatePasswordInput, matchErr error,
) (rejection, err error) {
	current, err := c.userRepo.FindByIDForUpdate(ctx, in.User.ID())
	if err != nil {
		return nil, fmt.Errorf("lock user: %w", err)
	}

	now := c.clock.Now()
	switch user.JudgeLockedRow(current, in.User, now) {
	case user.LockedRowLocked:
		return ErrReauthenticationLocked, nil
	case user.LockedRowPasswordChanged:
		return fmt.Errorf("compare password: %w", user.ErrPasswordMismatch), nil
	case user.LockedRowAccepted:
	}

	if matchErr != nil {
		if err := c.failures.record(ctx, current, now); err != nil {
			return nil, err
		}
		return fmt.Errorf("compare password: %w", matchErr), nil
	}

	if current.FailedLoginCount() != 0 || current.LockedUntil() != nil {
		if err := c.userRepo.Update(ctx, current.ClearLoginFailures()); err != nil {
			return nil, fmt.Errorf("clear login failures: %w", err)
		}
	}
	if err := c.sessionRepo.Update(ctx, in.Session.MarkReauthenticated(now)); err != nil {
		return nil, fmt.Errorf("mark session reauthenticated: %w", err)
	}
	return nil, nil
}
