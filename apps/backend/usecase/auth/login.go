package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type LoginInput struct {
	Email    string
	Password string
}

type LoginCommand struct {
	userRepo         user.Repository
	sessionRepo      session.Repository
	notificationRepo emailnotification.Repository
	tx               usecase.TransactionManager
	clock            usecase.Clock
	templates        emailnotification.TemplateRegistry
	origin           WebAppOrigin
}

func NewLoginCommand(
	ur user.Repository,
	sr session.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin WebAppOrigin,
) *LoginCommand {
	return &LoginCommand{
		userRepo: ur, sessionRepo: sr, notificationRepo: nr, tx: tx, clock: clock, templates: templates, origin: origin,
	}
}

// Execute runs exactly one bcrypt comparison for every rejected login,
// whatever the reason, and returns the same error class, so the response
// cannot tell a locked account, an unknown email or a malformed password
// apart from a wrong password (SPEC-011, #240).
func (c *LoginCommand) Execute(ctx context.Context, in LoginInput) (*AuthOutput, error) {
	email, err := user.NewEmail(in.Email)
	if err != nil {
		return nil, &domain.ValidationError{Details: []domain.ValidationDetail{toValidationDetail("email", err)}}
	}

	u, findErr := c.userRepo.FindByEmail(ctx, email)
	notFound := errors.Is(findErr, user.ErrUserNotFound)
	if findErr != nil && !notFound {
		return nil, fmt.Errorf("find user: %w", findErr)
	}

	// bcrypt runs before the row lock so the lock is held only for the
	// short read-judge-write below.
	matchErr := comparePassword(u, notFound, in.Password)
	if notFound {
		// Unknown emails are never counted (SPEC-011).
		return nil, fmt.Errorf("find user: %w", findErr)
	}
	if !u.HasPassword() {
		// Without a password there is nothing to guess, so the failure is
		// not counted and the row is not locked (SPEC-012).
		return nil, fmt.Errorf("compare password: %w", user.ErrPasswordMismatch)
	}

	var out *AuthOutput
	if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		var txErr error
		out, txErr = c.judge(ctx, u, matchErr)
		return txErr
	}); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, fmt.Errorf("compare password: %w", user.ErrPasswordMismatch)
	}
	return out, nil
}

// comparePassword runs the single bcrypt comparison of a login attempt.
// Unknown emails pay the same bcrypt cost as a wrong password so they cannot
// be distinguished by response time (SPEC-011). Found users are compared via
// User.ComparePasswordOnce.
func comparePassword(u user.User, notFound bool, plain string) error {
	if notFound {
		password, err := user.NewLoginPassword(plain)
		if err != nil {
			return user.RejectMalformedPassword(plain)
		}
		return user.CompareDummyPassword(password)
	}
	return u.ComparePasswordOnce(plain)
}

// judge decides the login on the row it locks, so concurrent logins for the
// same account serialize. A nil output with a nil error rejects the login
// but still commits, keeping the counted failure or the lock.
func (c *LoginCommand) judge(ctx context.Context, compared user.User, matchErr error) (*AuthOutput, error) {
	current, err := c.userRepo.FindByIDForUpdate(ctx, compared.ID())
	if errors.Is(err, user.ErrUserNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock user: %w", err)
	}

	now := c.clock.Now()
	if user.JudgeLockedRow(current, compared, now) != user.LockedRowAccepted {
		return nil, nil
	}

	if matchErr != nil {
		return nil, c.recordFailure(ctx, compared, current)
	}
	return c.succeed(ctx, current, now)
}

// succeed clears the counted failures and starts a session.
func (c *LoginCommand) succeed(ctx context.Context, current user.User, now time.Time) (*AuthOutput, error) {
	if current.FailedLoginCount() != 0 || current.LockedUntil() != nil {
		if err := c.userRepo.Update(ctx, current.ClearLoginFailures()); err != nil {
			return nil, fmt.Errorf("clear login failures: %w", err)
		}
	}
	token, err := session.GenerateToken()
	if err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}
	// Only the token's hash is stored (ADR-033).
	if _, err := c.sessionRepo.Create(
		ctx, current.ID(), token.Hash(), session.ExpiresAt(now), session.IssuedViaPassword,
	); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	return &AuthOutput{User: current, SessionToken: token}, nil
}

func (c *LoginCommand) recordFailure(ctx context.Context, recipient, current user.User) error {
	now := c.clock.Now()
	next, locked := current.RecordLoginFailure(now)
	if err := c.userRepo.Update(ctx, next); err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	if !locked {
		return nil
	}
	return requestEmail(ctx, c.notificationRepo, c.templates, recipient, emailnotification.EmailKindAccountLocked,
		map[string]string{emailnotification.ParamResetRequestURL: c.origin.ResetRequestURL()}, now)
}
