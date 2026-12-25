package sso

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

// LinkIdentityInput carries the plaintext token from the sso_link cookie and
// the password (and, for an account with two-factor authentication, the
// authenticator code) the user typed to confirm ownership of their account.
type LinkIdentityInput struct {
	Token    ssolinkrequest.Token
	Password string
	// Code is ignored while the account has two-factor authentication
	// disabled.
	Code string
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
	credRepo  tfc.Repository
	tx        usecase.TransactionManager
	clock     usecase.Clock
	cipher    totp.SecretCipher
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
	cr tfc.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	cipher totp.SecretCipher,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
) *LinkIdentityCommand {
	return &LinkIdentityCommand{
		linkRepo: lr, userRepo: ur, idRepo: ir, sessRepo: sr, notifRepo: nr, credRepo: cr,
		tx: tx, clock: clock, cipher: cipher, templates: templates, origin: origin,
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

	// A rejection is kept out of RunInTx's result because it must commit the
	// counted failure.
	var (
		auth      *authuc.AuthOutput
		rejection error
	)
	if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		var txErr error
		auth, rejection, txErr = c.confirm(ctx, req, u, in.Code, matchErr)
		return txErr
	}); err != nil {
		return out, err
	}
	if rejection != nil {
		return out, rejection
	}
	out.Auth = auth
	return out, nil
}

// confirm runs the atomic part of the link confirmation inside the caller's
// transaction. A non-nil rejection with a nil error means the link was refused
// and the transaction should still commit (to persist the failure counter or
// the lock).
func (c *LinkIdentityCommand) confirm(
	ctx context.Context,
	req ssolinkrequest.SSOLinkRequest,
	compared user.User,
	code string,
	matchErr error,
) (*authuc.AuthOutput, error, error) {
	// Lock users row before the link request row to match the deadlock
	// avoidance order in ssolinkrequest.Repository (SPEC-012), and before the
	// credential row like the other two-factor use cases (SPEC-016).
	current, err := c.userRepo.FindByIDForUpdate(ctx, compared.ID())
	if errors.Is(err, user.ErrUserNotFound) {
		// User deleted between the pre-tx lookup and now.
		return nil, nil, fmt.Errorf("lock user: %w", ssolinkrequest.ErrSSOLinkRequestNotFound)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("lock user: %w", err)
	}

	lockedReq, err := c.lockRequest(ctx, req)
	if err != nil {
		return nil, nil, err
	}

	cred, err := c.lockCredential(ctx, current)
	if err != nil {
		return nil, nil, err
	}
	// Two-factor authentication may have been enabled after the page loaded.
	// This asks the page to show the code input, so it is answered before the
	// password and the lock are judged and is not counted (SPEC-016).
	if cred != nil && strings.TrimSpace(code) == "" {
		return nil, ErrLinkTwoFactorRequired, nil
	}

	now := c.clock.Now()

	// Rejections commit without changing the account.
	switch user.JudgeLockedRow(current, compared, now) {
	case user.LockedRowLocked:
		return nil, ErrLinkAccountLocked, nil
	case user.LockedRowPasswordChanged:
		return nil, fmt.Errorf("compare password: %w", user.ErrPasswordMismatch), nil
	case user.LockedRowAccepted:
	}

	return c.verifyAndLink(ctx, lockedReq, compared, current, cred, code, matchErr, now)
}

func (c *LinkIdentityCommand) lockRequest(
	ctx context.Context, req ssolinkrequest.SSOLinkRequest,
) (ssolinkrequest.SSOLinkRequest, error) {
	lockedReq, err := c.linkRepo.FindByTokenHashForUpdate(ctx, req.TokenHash())
	if err != nil {
		return nil, fmt.Errorf("lock link request: %w", err)
	}
	if lockedReq.IsExpired(c.clock.Now()) {
		return nil, fmt.Errorf("lock link request: %w", ssolinkrequest.ErrSSOLinkRequestExpired)
	}
	return lockedReq, nil
}

// lockCredential returns nil while two-factor authentication is disabled.
func (c *LinkIdentityCommand) lockCredential(ctx context.Context, u user.User) (tfc.TwoFactorCredential, error) {
	cred, err := c.credRepo.FindByUserIDForUpdate(ctx, u.ID())
	if errors.Is(err, tfc.ErrTwoFactorNotEnabled) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock two-factor credential: %w", err)
	}
	return cred, nil
}

// verifyAndLink checks the password and then the code, so one submission
// counts at most one failure (SPEC-016).
func (c *LinkIdentityCommand) verifyAndLink(
	ctx context.Context,
	req ssolinkrequest.SSOLinkRequest,
	compared, current user.User,
	cred tfc.TwoFactorCredential,
	code string,
	matchErr error,
	now time.Time,
) (*authuc.AuthOutput, error, error) {
	if matchErr != nil {
		if err := c.recordFailure(ctx, compared, current, now); err != nil {
			return nil, nil, err
		}
		return nil, fmt.Errorf("compare password: %w", user.ErrPasswordMismatch), nil
	}

	if cred != nil {
		rejection, err := c.verifyCode(ctx, cred, code, compared, current, now)
		if rejection != nil || err != nil {
			return nil, rejection, err
		}
	}

	a, err := c.link(ctx, req, current, now)
	return a, nil, err
}

// verifyCode records the accepted time step in the link's transaction so the
// code cannot be accepted again (SPEC-016).
func (c *LinkIdentityCommand) verifyCode(
	ctx context.Context,
	cred tfc.TwoFactorCredential,
	code string,
	compared, current user.User,
	now time.Time,
) (error, error) {
	verified, err := cred.VerifyCode(c.cipher, code, now)
	if errors.Is(err, tfc.ErrTotpCodeMismatch) {
		if err := c.recordFailure(ctx, compared, current, now); err != nil {
			return nil, err
		}
		return tfc.ErrTotpCodeMismatch, nil
	}
	if err != nil {
		return nil, fmt.Errorf("verify TOTP code: %w", err)
	}
	if err := c.credRepo.UpdateVerification(ctx, verified); err != nil {
		return nil, fmt.Errorf("update two-factor verification: %w", err)
	}
	return nil, nil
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
	if _, err := c.sessRepo.Create(
		ctx, current.ID(), token.Hash(), session.ExpiresAt(now), session.IssuedViaSSO,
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
