package sso

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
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
	linkRepo  ssolinkrequest.Repository
	userRepo  user.Repository
	idRepo    useridentity.Repository
	sessRepo  session.Repository
	notifRepo emailnotification.Repository
	tx        usecase.TransactionManager
	clock     usecase.Clock
	templates emailnotification.TemplateRegistry
	origin    authuc.WebAppOrigin
}

// NewLinkIdentityCommand constructs a LinkIdentityCommand.
func NewLinkIdentityCommand(
	lr ssolinkrequest.Repository,
	ur user.Repository,
	ir useridentity.Repository,
	sr session.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
) *LinkIdentityCommand {
	return &LinkIdentityCommand{
		linkRepo: lr, userRepo: ur, idRepo: ir, sessRepo: sr, notifRepo: nr,
		tx: tx, clock: clock, templates: templates, origin: origin,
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
	matchErr := u.ComparePasswordOnce(in.Password)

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
) (*authuc.AuthOutput, bool, error) {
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

	// Rejections commit without changing the account; the outer Execute maps
	// them to ErrLinkAccountLocked or ErrPasswordMismatch.
	switch user.JudgeLockedRow(current, compared, now) {
	case user.LockedRowLocked:
		return nil, true, nil
	case user.LockedRowPasswordChanged:
		return nil, false, nil
	case user.LockedRowAccepted:
	}

	if matchErr != nil {
		// The failure must commit, so this returns no error on success.
		return nil, false, c.recordFailure(ctx, compared, current, now)
	}

	a, err := c.link(ctx, lockedReq, current, now)
	return a, false, err
}

// link creates the identity, clears the counted failures, deletes the link
// request and starts the session, all within the caller's transaction
// (SPEC-012).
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

	// A clean account skips the UPDATE.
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
	// Only the token's hash is stored (ADR-033).
	// Issued as password until #686 records sso; that is the stricter side
	// for disabling two-factor authentication.
	if _, err := c.sessRepo.Create(
		ctx, current.ID(), token.Hash(), session.ExpiresAt(now), session.IssuedViaPassword,
	); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	return &authuc.AuthOutput{User: current, SessionToken: token}, nil
}

// recordFailure counts the wrong password like a failed login (SPEC-011). The
// lock notification is requested in the same transaction as the lock, so
// both commit or roll back together (ADR-038).
func (c *LinkIdentityCommand) recordFailure(ctx context.Context, recipient, current user.User, now time.Time) error {
	next, locked := current.RecordLoginFailure(now)
	if err := c.userRepo.Update(ctx, next); err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	if !locked {
		return nil
	}
	n, err := emailnotification.New(
		uuid.New(), recipient, emailnotification.EmailKindAccountLocked,
		emailnotification.NewTemplateParams(map[string]string{
			emailnotification.ParamResetRequestURL: c.origin.ResetRequestURL(),
		}),
		c.templates, now,
	)
	if err != nil {
		return fmt.Errorf("build account_locked email: %w", err)
	}
	if err := c.notifRepo.Create(ctx, n); err != nil {
		return fmt.Errorf("request account_locked email: %w", err)
	}
	return nil
}
