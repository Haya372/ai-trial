package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

const fieldNewPassword = "newPassword"

// ChangePasswordInput carries the session of the request and its user as
// they were read before the row lock.
type ChangePasswordInput struct {
	User            user.User
	Session         session.Session
	CurrentPassword string
	NewPassword     string
}

type ChangePasswordCommand struct {
	userRepo         user.Repository
	sessionRepo      session.Repository
	changeRepo       emailchangerequest.Repository
	challengeRepo    twofactorchallenge.Repository
	notificationRepo emailnotification.Repository
	tx               usecase.TransactionManager
	clock            usecase.Clock
	templates        emailnotification.TemplateRegistry
	origin           WebAppOrigin
}

func NewChangePasswordCommand(
	ur user.Repository,
	sr session.Repository,
	cr emailchangerequest.Repository,
	chr twofactorchallenge.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin WebAppOrigin,
) *ChangePasswordCommand {
	return &ChangePasswordCommand{
		userRepo: ur, sessionRepo: sr, changeRepo: cr, challengeRepo: chr, notificationRepo: nr,
		tx: tx, clock: clock, templates: templates, origin: origin,
	}
}

// Execute checks the new password before comparing the current one, so a
// malformed new password never counts as a failed attempt (SPEC-014).
func (c *ChangePasswordCommand) Execute(ctx context.Context, in ChangePasswordInput) error {
	if err := user.ValidatePassword(in.NewPassword); err != nil {
		return &domain.ValidationError{Details: []domain.ValidationDetail{toValidationDetail(fieldNewPassword, err)}}
	}
	if in.CurrentPassword == "" {
		return &domain.ValidationError{}
	}

	// bcrypt runs before the row lock so the lock is held only briefly. A
	// passwordless account is compared against the dummy hash and detected on
	// the locked row (SPEC-014).
	matchErr := in.User.ComparePasswordOnce(in.CurrentPassword)
	var password user.Password
	// Hashing only after a match keeps a wrong current password from costing
	// two bcrypt runs (SPEC-014).
	if matchErr == nil {
		var err error
		if password, err = user.NewPassword(in.NewPassword); err != nil {
			return fmt.Errorf("hash password: %w", err)
		}
	}

	// A rejection is kept out of RunInTx's result because it must commit the
	// counted failure.
	var rejection error
	if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		var txErr error
		rejection, txErr = c.judge(ctx, in, matchErr, password)
		return txErr
	}); err != nil {
		return err
	}
	return rejection
}

// judge decides on the row it locks, so concurrent attempts on the same
// account serialize. It returns the rejection first, then any failure that
// must roll back.
func (c *ChangePasswordCommand) judge(
	ctx context.Context, in ChangePasswordInput, matchErr error, password user.Password,
) (error, error) {
	current, err := c.userRepo.FindByIDForUpdate(ctx, in.User.ID())
	if err != nil {
		return nil, fmt.Errorf("lock user: %w", err)
	}
	// A concurrent change or setup that committed first deleted the other
	// sessions under this lock, so the request is answered as signed out
	// rather than judged on the changed password (SPEC-014).
	exists, err := c.sessionRepo.ExistsByID(ctx, in.Session.ID())
	if err != nil {
		return nil, fmt.Errorf("check session: %w", err)
	}
	if !exists {
		return nil, fmt.Errorf("check session %s: %w", in.Session.ID(), session.ErrSessionNotFound)
	}
	if !current.HasPassword() {
		return nil, fmt.Errorf("change password: %w", user.ErrPasswordNotSet)
	}

	now := c.clock.Now()
	switch user.JudgeLockedRow(current, in.User, now) {
	case user.LockedRowLocked:
		return ErrAccountLocked, nil
	case user.LockedRowPasswordChanged:
		return fmt.Errorf("compare password: %w", user.ErrPasswordMismatch), nil
	case user.LockedRowAccepted:
	}

	if matchErr != nil {
		if err := c.recordFailure(ctx, current, now); err != nil {
			return nil, err
		}
		return fmt.Errorf("compare password: %w", matchErr), nil
	}

	return nil, c.succeed(ctx, current, in.Session, password, now)
}

func (c *ChangePasswordCommand) succeed(
	ctx context.Context, current user.User, sess session.Session, password user.Password, now time.Time,
) error {
	changed, err := current.ChangePassword(password)
	if err != nil {
		return fmt.Errorf("change password: %w", err)
	}
	if err := c.userRepo.Update(ctx, changed); err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	if err := c.sessionRepo.Update(ctx, sess.MarkReauthenticated(now)); err != nil {
		return fmt.Errorf("mark session reauthenticated: %w", err)
	}
	if err := c.sessionRepo.DeleteOthersByUserID(ctx, current.ID(), sess.ID()); err != nil {
		return fmt.Errorf("delete other sessions: %w", err)
	}
	if err := c.changeRepo.DeleteByUserID(ctx, current.ID()); err != nil {
		return fmt.Errorf("delete email change request: %w", err)
	}
	// A challenge issued with the old password must not let its holder finish
	// signing in (SPEC-016).
	if err := c.challengeRepo.DeleteByUserID(ctx, current.ID()); err != nil {
		return fmt.Errorf("delete two-factor challenges: %w", err)
	}
	return nil
}

func (c *ChangePasswordCommand) recordFailure(ctx context.Context, current user.User, now time.Time) error {
	next, locked := current.RecordLoginFailure(now)
	if err := c.userRepo.Update(ctx, next); err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	if !locked {
		return nil
	}
	return requestEmail(ctx, c.notificationRepo, c.templates, current, emailnotification.EmailKindAccountLocked,
		map[string]string{emailnotification.ParamResetRequestURL: c.origin.ResetRequestURL()}, now)
}
