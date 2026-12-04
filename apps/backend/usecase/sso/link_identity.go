package sso

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

// LinkIdentityInput carries the plaintext token from the sso_link cookie and
// the password the user typed to confirm ownership of their account.
type LinkIdentityInput struct {
	Token    ssolinkrequest.Token
	Password string
}

// LinkIdentityOutput carries the Provider from the link request (always set
// when the request was found, even on error) and the AuthOutput on success.
type LinkIdentityOutput struct {
	// Provider is set whenever the link request was found, so the handler can
	// label metrics even for failure responses after that point.
	Provider string
	// Auth is non-nil only on success.
	Auth *authuc.AuthOutput
}

// LinkIdentityCommand confirms a pending link request: it verifies the
// account password with the same rules as LoginCommand, then atomically links
// the IdP account and starts a session.
type LinkIdentityCommand struct {
	linkRepo ssolinkrequest.Repository
	userRepo user.Repository
	idRepo   useridentity.Repository
	sessRepo session.Repository
	failures *authuc.LoginFailureRecorder
	tx       usecase.TransactionManager
	clock    usecase.Clock
}

// NewLinkIdentityCommand constructs a LinkIdentityCommand.
func NewLinkIdentityCommand(
	lr ssolinkrequest.Repository,
	ur user.Repository,
	ir useridentity.Repository,
	sr session.Repository,
	failures *authuc.LoginFailureRecorder,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) *LinkIdentityCommand {
	return &LinkIdentityCommand{
		linkRepo: lr, userRepo: ur, idRepo: ir, sessRepo: sr,
		failures: failures, tx: tx, clock: clock,
	}
}

// Execute confirms the link: validates the password, verifies the link request
// and user, compares the password outside the transaction, then atomically
// links the identity and creates a session. Provider in the output is set
// whenever the link request was found (even on subsequent errors) so the
// handler can record metrics with the correct provider label.
func (c *LinkIdentityCommand) Execute(ctx context.Context, in LinkIdentityInput) (LinkIdentityOutput, error) {
	if in.Password == "" {
		return LinkIdentityOutput{}, &domain.ValidationError{
			Details: []domain.ValidationDetail{{Field: "password", Code: "REQUIRED", Message: "password is required"}},
		}
	}

	req, err := c.linkRepo.FindByTokenHash(ctx, in.Token.Hash())
	if err != nil {
		return LinkIdentityOutput{}, fmt.Errorf("find link request: %w", err)
	}
	if req.IsExpired(c.clock.Now()) {
		return LinkIdentityOutput{Provider: req.Provider()}, ssolinkrequest.ErrSSOLinkRequestExpired
	}

	out := LinkIdentityOutput{Provider: req.Provider()}

	u, err := c.userRepo.FindByID(ctx, req.UserID())
	if errors.Is(err, user.ErrUserNotFound) {
		// A deleted user means the link request is stale (SPEC-012).
		return out, ssolinkrequest.ErrSSOLinkRequestNotFound
	}
	if err != nil {
		return out, fmt.Errorf("find user: %w", err)
	}

	// bcrypt runs before the row lock so the lock is held only briefly (same
	// rule as LoginCommand). The result is re-evaluated inside the transaction
	// against the locked row to handle concurrent password resets.
	matchErr := authuc.ComparePasswordOnce(u, in.Password)

	var auth *authuc.AuthOutput
	var locked bool
	if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		var txErr error
		auth, locked, txErr = c.confirm(ctx, req, u, matchErr)
		return txErr
	}); err != nil {
		return out, err
	}
	if auth == nil {
		if locked {
			return out, ErrLinkAccountLocked
		}
		return out, fmt.Errorf("compare password: %w", user.ErrPasswordMismatch)
	}
	out.Auth = auth
	return out, nil
}

// confirm runs the atomic part of the link confirmation inside the caller's
// transaction. A nil auth with a nil error means the login was rejected and
// the transaction should still commit (to persist the failure counter or the
// lock); locked indicates whether the rejection was an account lock. The outer
// Execute reads locked to return ErrLinkAccountLocked or ErrPasswordMismatch.
func (c *LinkIdentityCommand) confirm(
	ctx context.Context,
	req ssolinkrequest.SSOLinkRequest,
	compared user.User,
	matchErr error,
) (auth *authuc.AuthOutput, locked bool, err error) {
	// Lock users row before the link request row to match the deadlock
	// avoidance order in ssolinkrequest.Repository (SPEC-012).
	current, err := c.userRepo.FindByIDForUpdate(ctx, compared.ID())
	if errors.Is(err, user.ErrUserNotFound) {
		// User deleted between the pre-tx lookup and now.
		return nil, false, fmt.Errorf("lock user: %w", ssolinkrequest.ErrSSOLinkRequestNotFound)
	}
	if err != nil {
		return nil, false, fmt.Errorf("lock user: %w", err)
	}

	lockedReq, err := c.linkRepo.FindByTokenHashForUpdate(ctx, req.TokenHash())
	if errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		return nil, false, fmt.Errorf("lock link request: %w", ssolinkrequest.ErrSSOLinkRequestNotFound)
	}
	if err != nil {
		return nil, false, fmt.Errorf("lock link request: %w", err)
	}
	if lockedReq.IsExpired(c.clock.Now()) {
		return nil, false, fmt.Errorf("lock link request: %w", ssolinkrequest.ErrSSOLinkRequestExpired)
	}

	now := c.clock.Now()

	if current.IsLocked(now) {
		// Commit without changes; the outer Execute will return ErrLinkAccountLocked.
		return nil, true, nil
	}
	// A different hash means a password reset committed after the comparison
	// above; its result says nothing about the new password (same as LoginCommand).
	if current.PasswordHash() != compared.PasswordHash() {
		return nil, false, nil
	}

	if matchErr != nil {
		// Record the failure (may lock the account) and commit.
		return nil, false, c.failures.Record(ctx, compared, current)
	}

	a, err := c.link(ctx, lockedReq, current, now)
	return a, false, err
}

// link performs the actual identity creation, optional failure-counter clear,
// link request deletion and session creation — all within the caller's
// transaction.
func (c *LinkIdentityCommand) link(
	ctx context.Context,
	req ssolinkrequest.SSOLinkRequest,
	current user.User,
	now time.Time,
) (*authuc.AuthOutput, error) {
	identity, err := useridentity.New(current.ID(), req.Provider(), req.Subject(), now)
	if err != nil {
		return nil, fmt.Errorf("build identity: %w", err)
	}
	if err := c.idRepo.Create(ctx, identity); err != nil {
		return nil, fmt.Errorf("create identity: %w", err)
	}

	// Clear counters only when there is something to clear, so a clean account
	// does not get an unnecessary UPDATE.
	if current.FailedLoginCount() != 0 || current.LockedUntil() != nil {
		if err := c.userRepo.Update(ctx, current.ClearLoginFailures()); err != nil {
			return nil, fmt.Errorf("clear login failures: %w", err)
		}
	}

	if err := c.linkRepo.DeleteByTokenHash(ctx, req.TokenHash()); err != nil {
		return nil, fmt.Errorf("delete link request: %w", err)
	}

	token, err := session.GenerateToken()
	if err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}
	// Only the token hash is stored (ADR-033).
	if _, err := c.sessRepo.Create(ctx, current.ID(), token.Hash(), session.ExpiresAt(now)); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	return &authuc.AuthOutput{User: current, SessionToken: token}, nil
}
