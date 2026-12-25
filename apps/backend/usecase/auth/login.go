package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type LoginInput struct {
	Email    string
	Password string
}

// LoginStatus tells whether the matching password opened a session or only
// started the second step of two-factor authentication (SPEC-016).
type LoginStatus string

const (
	LoginStatusLoggedIn          LoginStatus = "logged_in"
	LoginStatusTwoFactorRequired LoginStatus = "two_factor_required"
)

// LoginOutput holds SessionToken for LoginStatusLoggedIn and ChallengeToken
// for LoginStatusTwoFactorRequired; the other token is empty.
type LoginOutput struct {
	Status         LoginStatus
	User           user.User
	SessionToken   session.Token
	ChallengeToken twofactorchallenge.Token
	// TwoFactorEnabled is the state the login saw under the users row lock,
	// kept apart from Status so that logins_total can catch a session issued
	// to a two-factor account (SPEC-016 success metric).
	TwoFactorEnabled bool
}

type LoginDeps struct {
	Users         user.Repository
	Sessions      session.Repository
	Notifications emailnotification.Repository
	Credentials   twofactorcredential.Repository
	Challenges    twofactorchallenge.Repository
	Tx            usecase.TransactionManager
	Clock         usecase.Clock
	Templates     emailnotification.TemplateRegistry
	Origin        WebAppOrigin
}

type LoginCommand struct {
	d LoginDeps
}

func NewLoginCommand(d LoginDeps) *LoginCommand {
	return &LoginCommand{d: d}
}

// Execute runs exactly one bcrypt comparison for every rejected login,
// whatever the reason, and returns the same error class, so the response
// cannot tell a locked account, an unknown email or a malformed password
// apart from a wrong password (SPEC-011, #240).
func (c *LoginCommand) Execute(ctx context.Context, in LoginInput) (*LoginOutput, error) {
	email, err := user.NewEmail(in.Email)
	if err != nil {
		return nil, &domain.ValidationError{Details: []domain.ValidationDetail{toValidationDetail("email", err)}}
	}

	u, findErr := c.d.Users.FindByEmail(ctx, email)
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

	var out *LoginOutput
	if err := c.d.Tx.RunInTx(ctx, func(ctx context.Context) error {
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
func (c *LoginCommand) judge(ctx context.Context, compared user.User, matchErr error) (*LoginOutput, error) {
	current, err := c.d.Users.FindByIDForUpdate(ctx, compared.ID())
	if errors.Is(err, user.ErrUserNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock user: %w", err)
	}

	now := c.d.Clock.Now()
	if user.JudgeLockedRow(current, compared, now) != user.LockedRowAccepted {
		return nil, nil
	}

	if matchErr != nil {
		return nil, c.recordFailure(ctx, compared, current)
	}
	// Read under the users row lock, which enablement also takes, so an
	// enablement racing the bcrypt comparison is seen or waited for
	// (SPEC-016).
	_, err = c.d.Credentials.FindByUserID(ctx, current.ID())
	if err != nil && !errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled) {
		return nil, fmt.Errorf("find two-factor credential: %w", err)
	}
	enabled := err == nil

	var out *LoginOutput
	if enabled {
		out, err = c.requireSecondFactor(ctx, current, now)
	} else {
		out, err = c.succeed(ctx, current, now)
	}
	if err != nil {
		return nil, err
	}
	// Set here from the lookup, not by each branch, so that the label still
	// tells the truth if a branch is ever taken for the wrong state.
	out.TwoFactorEnabled = enabled
	return out, nil
}

// requireSecondFactor starts the second step. The counted failures are kept
// until the second step succeeds, so that knowing the password does not let
// anyone try more second factors than the lock allows (SPEC-016).
func (c *LoginCommand) requireSecondFactor(
	ctx context.Context, current user.User, now time.Time,
) (*LoginOutput, error) {
	challenge, token, err := twofactorchallenge.Issue(current.ID(), now)
	if err != nil {
		return nil, fmt.Errorf("issue two-factor challenge: %w", err)
	}
	if err := c.d.Challenges.Create(ctx, challenge); err != nil {
		return nil, fmt.Errorf("create two-factor challenge: %w", err)
	}
	return &LoginOutput{Status: LoginStatusTwoFactorRequired, User: current, ChallengeToken: token}, nil
}

// succeed clears the counted failures and starts a session.
func (c *LoginCommand) succeed(ctx context.Context, current user.User, now time.Time) (*LoginOutput, error) {
	if current.FailedLoginCount() != 0 || current.LockedUntil() != nil {
		if err := c.d.Users.Update(ctx, current.ClearLoginFailures()); err != nil {
			return nil, fmt.Errorf("clear login failures: %w", err)
		}
	}
	token, err := session.GenerateToken()
	if err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}
	// Only the token's hash is stored (ADR-033).
	if _, err := c.d.Sessions.Create(
		ctx, current.ID(), token.Hash(), session.ExpiresAt(now), session.IssuedViaPassword,
	); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	return &LoginOutput{Status: LoginStatusLoggedIn, User: current, SessionToken: token}, nil
}

func (c *LoginCommand) recordFailure(ctx context.Context, recipient, current user.User) error {
	now := c.d.Clock.Now()
	next, locked := current.RecordLoginFailure(now)
	if err := c.d.Users.Update(ctx, next); err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	if !locked {
		return nil
	}
	return requestEmail(ctx, c.d.Notifications, c.d.Templates, recipient, emailnotification.EmailKindAccountLocked,
		map[string]string{emailnotification.ParamResetRequestURL: c.d.Origin.ResetRequestURL()}, now)
}
