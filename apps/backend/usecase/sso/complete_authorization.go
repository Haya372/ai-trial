package sso

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// CompleteAuthorizationStatus describes how the callback resolved.
type CompleteAuthorizationStatus string

const (
	StatusLoggedIn     CompleteAuthorizationStatus = "logged_in"
	StatusRegistered   CompleteAuthorizationStatus = "registered"
	StatusLinkRequired CompleteAuthorizationStatus = "link_required"
)

// CompleteAuthorizationInput carries all values from the callback request.
type CompleteAuthorizationInput struct {
	Provider    string
	Code        string
	State       string // from request body
	CookieState string // from sso_state cookie (empty when absent)
}

// CompleteAuthorizationOutput describes the result to the handler.
type CompleteAuthorizationOutput struct {
	Status       CompleteAuthorizationStatus
	SessionToken session.Token        // set for logged_in and registered
	LinkToken    ssolinkrequest.Token // set for link_required
	Email        user.Email           // set for link_required
}

// CompleteAuthorizationCommand processes the IdP callback and branches into
// logged_in, registered or link_required (SPEC-012).
type CompleteAuthorizationCommand struct {
	registry     *IdentityProviderRegistry
	authRepo     ssoauthorization.Repository
	identityRepo useridentity.Repository
	userRepo     user.Repository
	sessionRepo  session.Repository
	linkRepo     ssolinkrequest.Repository
	tx           usecase.TransactionManager
	clock        usecase.Clock
}

// NewCompleteAuthorizationCommand wires all dependencies for the command.
func NewCompleteAuthorizationCommand(
	registry *IdentityProviderRegistry,
	authRepo ssoauthorization.Repository,
	identityRepo useridentity.Repository,
	userRepo user.Repository,
	sessionRepo session.Repository,
	linkRepo ssolinkrequest.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) *CompleteAuthorizationCommand {
	return &CompleteAuthorizationCommand{
		registry:     registry,
		authRepo:     authRepo,
		identityRepo: identityRepo,
		userRepo:     userRepo,
		sessionRepo:  sessionRepo,
		linkRepo:     linkRepo,
		tx:           tx,
		clock:        clock,
	}
}

// Execute runs the callback flow:
//  1. Validate provider, state and consume the authorization record.
//  2. Exchange the code with the IdP (outside the transaction).
//  3. Branch on whether the IdP account is already linked.
func (c *CompleteAuthorizationCommand) Execute(
	ctx context.Context, in CompleteAuthorizationInput,
) (CompleteAuthorizationOutput, error) {
	// Step 1: provider must be registered.
	idp, err := c.registry.Get(in.Provider)
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("complete authorization: %w", err)
	}

	// Step 2: state must match the cookie (login CSRF prevention, SPEC-012).
	if err := validateSSOState(in.CookieState, in.State); err != nil {
		return CompleteAuthorizationOutput{}, err
	}

	// Step 3: consume the authorization record inside a transaction so
	// concurrent callbacks for the same state serialize on the row lock.
	now := c.clock.Now()
	auth, err := c.consumeAuthorization(ctx, in.Provider, in.State, now)
	if err != nil {
		return CompleteAuthorizationOutput{}, err
	}

	// Step 4: exchange the code with the IdP within a 2-second budget.
	claims, err := exchangeCode(ctx, idp, in.Code, auth)
	if err != nil {
		return CompleteAuthorizationOutput{}, err
	}

	// Step 5: check if the IdP account is already linked (outside tx).
	identity, linked, err := c.checkIdentityLinked(ctx, in.Provider, claims.Subject)
	if err != nil {
		return CompleteAuthorizationOutput{}, err
	}
	if linked {
		// Already linked: log in without checking email or email_verified,
		// even while the account is locked, and leave the users row as is
		// (SPEC-012).
		var out CompleteAuthorizationOutput
		if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
			o, err := c.issueSessionInTx(ctx, identity, now)
			out = o
			return err
		}); err != nil {
			return CompleteAuthorizationOutput{}, err
		}
		return out, nil
	}

	// Step 6: unlinked — check email_verified first (SPEC-012 priority).
	if !claims.EmailVerified {
		return CompleteAuthorizationOutput{}, ErrSSOEmailUnverified
	}
	email, err := user.NewEmail(claims.Email)
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("%w: %w", ErrIdentityProviderFailed, err)
	}

	// Step 7: advisory lock + re-check + branch.
	return c.handleUnlinked(ctx, in.Provider, claims.Subject, email, claims.Name, now)
}

// exchangeCode exchanges the authorization code within idpTimeout and
// reports every failure, including an unusable ID token, as
// ErrIdentityProviderFailed (502, SPEC-012).
func exchangeCode(
	ctx context.Context, idp IdentityProvider, code string, auth ssoauthorization.SSOAuthorization,
) (IdPClaims, error) {
	exchangeCtx, cancel := context.WithTimeout(ctx, idpTimeout)
	defer cancel()
	claims, err := idp.ExchangeCode(exchangeCtx, code, auth.CodeVerifier(), auth.Nonce())
	if err != nil {
		return IdPClaims{}, fmt.Errorf("%w: %w", ErrIdentityProviderFailed, err)
	}
	// Without a subject the IdP account cannot be identified, so the response
	// is unusable rather than an internal error later on.
	if claims.Subject == "" {
		return IdPClaims{}, fmt.Errorf("%w: id token has no subject", ErrIdentityProviderFailed)
	}
	return claims, nil
}

// validateSSOState returns ErrSSOStateMismatch when the cookie is absent or
// does not equal the body state (SPEC-012 login CSRF prevention).
func validateSSOState(cookie, state string) error {
	if cookie == "" || cookie != state {
		return ErrSSOStateMismatch
	}
	return nil
}

// checkIdentityLinked returns (identity, true, nil) when found,
// (nil, false, nil) when not found, or (nil, false, err) on another error.
func (c *CompleteAuthorizationCommand) checkIdentityLinked(
	ctx context.Context, provider, subject string,
) (useridentity.UserIdentity, bool, error) {
	identity, err := c.identityRepo.FindByProviderSubject(ctx, provider, subject)
	if errors.Is(err, useridentity.ErrUserIdentityNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("find identity: %w", err)
	}
	return identity, true, nil
}

// consumeAuthorization fetches, verifies and deletes the authorization record
// in a transaction. When Verify fails or the request is not for login, the
// transaction rolls back and the record is kept (SPEC-012).
// The row lock serializes concurrent callbacks for the same state, so the
// second one finds no record (one-shot).
func (c *CompleteAuthorizationCommand) consumeAuthorization(
	ctx context.Context, provider, state string, now time.Time,
) (ssoauthorization.SSOAuthorization, error) {
	var auth ssoauthorization.SSOAuthorization
	if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		stateHash := ssoauthorization.NewState(state).Hash()
		a, err := c.authRepo.FindByStateHashForUpdate(ctx, stateHash)
		if err != nil {
			return fmt.Errorf("find authorization: %w", err)
		}
		if err := a.Verify(provider, now); err != nil {
			// Returning the error rolls the transaction back (SPEC-012).
			return err
		}
		// #615 adds the reauth branch. Until then, a request to confirm a
		// signed-in user's identity must not log in, register or link.
		if a.Purpose() != ssoauthorization.PurposeLogin {
			return fmt.Errorf("%w: not a login request", ssoauthorization.ErrSSOAuthorizationNotFound)
		}
		if err := c.authRepo.Delete(ctx, stateHash); err != nil {
			return fmt.Errorf("delete authorization: %w", err)
		}
		auth = a
		return nil
	}); err != nil {
		return nil, err
	}
	return auth, nil
}

// handleUnlinked acquires the email advisory lock and decides between
// registered, link_required and ErrSSOEmailAnotherMethod.
func (c *CompleteAuthorizationCommand) handleUnlinked(
	ctx context.Context,
	provider, subject string,
	email user.Email,
	name string,
	now time.Time,
) (CompleteAuthorizationOutput, error) {
	var out CompleteAuthorizationOutput
	if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		if err := c.userRepo.LockEmailIgnoringCase(ctx, email); err != nil {
			return fmt.Errorf("lock email: %w", err)
		}
		// Re-check: another goroutine may have linked the same sub while we waited.
		identity, err := c.identityRepo.FindByProviderSubject(ctx, provider, subject)
		if err != nil && !errors.Is(err, useridentity.ErrUserIdentityNotFound) {
			return fmt.Errorf("re-check identity: %w", err)
		}
		if err == nil {
			// Won the race → already linked.
			o, err := c.issueSessionInTx(ctx, identity, now)
			if err != nil {
				return err
			}
			out = o
			return nil
		}

		users, err := c.userRepo.FindAllByEmailIgnoringCase(ctx, email)
		if err != nil {
			return fmt.Errorf("find users by email: %w", err)
		}
		o, err := c.branchOnEmailMatches(ctx, provider, subject, email, name, users, now)
		if err != nil {
			return err
		}
		out = o
		return nil
	}); err != nil {
		return CompleteAuthorizationOutput{}, err
	}
	return out, nil
}

// branchOnEmailMatches picks the action based on how many local accounts
// share the email: 0 → register, 1 → linkOrConflict, 2+ → conflict.
func (c *CompleteAuthorizationCommand) branchOnEmailMatches(
	ctx context.Context, provider, subject string, email user.Email, name string, users []user.User, now time.Time,
) (CompleteAuthorizationOutput, error) {
	switch len(users) {
	case 0:
		return c.register(ctx, provider, subject, email, name, now)
	case 1:
		return c.linkOrConflict(ctx, provider, subject, users[0], now)
	default:
		return CompleteAuthorizationOutput{}, ErrSSOEmailAnotherMethod
	}
}

// register creates a passwordless account, links the IdP account and issues a session.
func (c *CompleteAuthorizationCommand) register(
	ctx context.Context, provider, subject string, email user.Email, name string, now time.Time,
) (CompleteAuthorizationOutput, error) {
	displayName := user.DisplayNameFromIdP(name, string(email))
	u, err := c.userRepo.CreateWithoutPassword(ctx, email, displayName)
	if err != nil {
		return CompleteAuthorizationOutput{}, registrationError("create user", err)
	}
	identity, err := useridentity.New(u.ID(), provider, subject, now)
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("create identity: %w", err)
	}
	if err := c.identityRepo.Create(ctx, identity); err != nil {
		return CompleteAuthorizationOutput{}, registrationError("create identity", err)
	}
	token, err := session.GenerateToken()
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("generate session token: %w", err)
	}
	if _, err := c.sessionRepo.Create(ctx, u.ID(), token.Hash(), session.ExpiresAt(now)); err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("create session: %w", err)
	}
	return CompleteAuthorizationOutput{Status: StatusRegistered, SessionToken: token}, nil
}

// registrationError maps a unique violation during SSO registration (a
// concurrent sign-up took the email or the IdP account) to
// ErrIdentityProviderFailed, which SPEC-012 returns as 502. Any other error,
// such as a database failure, stays an internal error.
func registrationError(op string, err error) error {
	if errors.Is(err, user.ErrEmailTaken) || errors.Is(err, useridentity.ErrIdentityAlreadyLinked) {
		return fmt.Errorf("%w: %s: %w", ErrIdentityProviderFailed, op, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}

// linkOrConflict handles the single-match case: decides between link_required
// and ErrSSOEmailAnotherMethod.
func (c *CompleteAuthorizationCommand) linkOrConflict(
	ctx context.Context, provider, subject string, u user.User, now time.Time,
) (CompleteAuthorizationOutput, error) {
	if !u.HasPassword() {
		return CompleteAuthorizationOutput{}, ErrSSOEmailAnotherMethod
	}
	_, err := c.identityRepo.FindByUserIDAndProvider(ctx, u.ID(), provider)
	if err != nil && !errors.Is(err, useridentity.ErrUserIdentityNotFound) {
		return CompleteAuthorizationOutput{}, fmt.Errorf("find identity by user and provider: %w", err)
	}
	if err == nil {
		// Same IdP already linked to this account.
		return CompleteAuthorizationOutput{}, ErrSSOEmailAnotherMethod
	}
	req, token, err := ssolinkrequest.Issue(ssolinkrequest.IssueParams{
		UserID:   u.ID(),
		Provider: provider,
		Subject:  subject,
		Email:    u.Email(),
	}, now)
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("issue link request: %w", err)
	}
	if err := c.linkRepo.ReplaceForUser(ctx, req); err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("store link request: %w", err)
	}
	return CompleteAuthorizationOutput{
		Status:    StatusLinkRequired,
		LinkToken: token,
		Email:     u.Email(),
	}, nil
}

// issueSessionInTx finds the user by id and creates a session within the
// current transaction context.
func (c *CompleteAuthorizationCommand) issueSessionInTx(
	ctx context.Context, identity useridentity.UserIdentity, now time.Time,
) (CompleteAuthorizationOutput, error) {
	u, err := c.userRepo.FindByID(ctx, identity.UserID())
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("find user: %w", err)
	}
	token, err := session.GenerateToken()
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("generate session token: %w", err)
	}
	if _, err := c.sessionRepo.Create(ctx, u.ID(), token.Hash(), session.ExpiresAt(now)); err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("create session: %w", err)
	}
	return CompleteAuthorizationOutput{Status: StatusLoggedIn, SessionToken: token}, nil
}
