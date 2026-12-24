package sso

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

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
	StatusLoggedIn        CompleteAuthorizationStatus = "logged_in"
	StatusRegistered      CompleteAuthorizationStatus = "registered"
	StatusLinkRequired    CompleteAuthorizationStatus = "link_required"
	StatusReauthenticated CompleteAuthorizationStatus = "reauthenticated"
)

// CompleteAuthorizationInput carries all values from the callback request.
type CompleteAuthorizationInput struct {
	Provider     string
	Code         string
	State        string // from request body
	CookieState  string // from sso_state cookie (empty when absent)
	SessionToken string // plaintext session_id cookie; empty when not sent
}

// CompleteAuthorizationOutput describes the result to the handler.
type CompleteAuthorizationOutput struct {
	Status       CompleteAuthorizationStatus
	Purpose      ssoauthorization.Purpose // set when the authorization row was found
	SessionToken session.Token            // set for logged_in and registered
	LinkToken    ssolinkrequest.Token     // set for link_required
	Email        user.Email               // set for link_required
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
//  2. Branch on the authorization's purpose (login or reauth).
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
	// The purpose is returned even on failure so the caller can record it
	// in the correct metric (SPEC-014).
	now := c.clock.Now()
	auth, purpose, err := c.consumeAuthorization(ctx, in.Provider, in.State, now)
	if err != nil {
		return CompleteAuthorizationOutput{Purpose: purpose}, err
	}

	// Step 4: branch on purpose.
	switch auth.Purpose() {
	case ssoauthorization.PurposeReauth:
		return c.handleReauth(ctx, in, idp, auth, now)
	case ssoauthorization.PurposeLogin:
		fallthrough
	default:
		// PurposeLogin: existing SSO login/register/link flow.
		return c.handleLogin(ctx, in, idp, auth, now)
	}
}

// handleLogin runs the existing SSO login / register / link flow (SPEC-012).
func (c *CompleteAuthorizationCommand) handleLogin(
	ctx context.Context, in CompleteAuthorizationInput, idp IdentityProvider,
	auth ssoauthorization.SSOAuthorization, now time.Time,
) (CompleteAuthorizationOutput, error) {
	// Exchange the code with the IdP within a 2-second budget.
	claims, err := exchangeCode(ctx, idp, in.Code, auth)
	if err != nil {
		return CompleteAuthorizationOutput{}, err
	}

	// Check if the IdP account is already linked (outside tx).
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

	// Unlinked — check email_verified first (SPEC-012 priority).
	if !claims.EmailVerified {
		return CompleteAuthorizationOutput{}, ErrSSOEmailUnverified
	}
	email, err := user.NewEmail(claims.Email)
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("%w: %w", ErrIdentityProviderFailed, err)
	}

	// Advisory lock + re-check + branch.
	return c.handleUnlinked(ctx, in.Provider, claims.Subject, email, claims.Name, now)
}

// handleReauth processes the IdP callback for a reauth authorization
// (SPEC-014). The steps run in the order the spec defines.
func (c *CompleteAuthorizationCommand) handleReauth(
	ctx context.Context, in CompleteAuthorizationInput, idp IdentityProvider,
	auth ssoauthorization.SSOAuthorization, now time.Time,
) (CompleteAuthorizationOutput, error) {
	out := CompleteAuthorizationOutput{Purpose: ssoauthorization.PurposeReauth}

	// Steps 1-3: session, session user and password checks before the IdP round-trip.
	sess, u, err := c.resolveReauthSession(ctx, in.SessionToken, auth)
	if err != nil {
		return out, err
	}

	// Step 4: exchange the code with the IdP.
	claims, err := exchangeCode(ctx, idp, in.Code, auth)
	if err != nil {
		return out, err
	}

	// Steps 5-6: linked identity and auth_time checks.
	if err := c.verifyReauthClaims(ctx, u.ID(), in.Provider, claims, auth); err != nil {
		return out, err
	}

	// Step 7: re-check the password under a users row lock and mark the session.
	if err := c.markReauthenticated(ctx, u.ID(), sess, now); err != nil {
		return out, err
	}

	out.Status = StatusReauthenticated
	return out, nil
}

// resolveReauthSession resolves the caller's session and user (step 1),
// checks the session user against the authorization's user (step 2) and
// rejects users with a password (step 3).
func (c *CompleteAuthorizationCommand) resolveReauthSession(
	ctx context.Context, token string, auth ssoauthorization.SSOAuthorization,
) (session.Session, user.User, error) {
	if token == "" {
		return nil, nil, ErrReauthUnauthorized
	}
	sess, err := c.sessionRepo.FindActiveByTokenHash(ctx, session.NewToken(token).Hash())
	if err != nil {
		return nil, nil, fmt.Errorf("find session for reauth: %w", err)
	}
	if sess == nil {
		return nil, nil, ErrReauthUnauthorized
	}
	u, err := c.userRepo.FindByID(ctx, sess.UserID())
	if err != nil {
		return nil, nil, fmt.Errorf("find user for reauth: %w", err)
	}
	if u == nil {
		return nil, nil, ErrReauthUnauthorized
	}

	userID, _ := auth.UserID() // PurposeReauth guarantees a value
	if sess.UserID() != userID {
		return nil, nil, ErrReauthSessionUserMismatch
	}
	if u.HasPassword() {
		return nil, nil, ErrReauthPasswordSet
	}
	return sess, u, nil
}

// verifyReauthClaims checks that the ID token belongs to the identity linked
// to the user (step 5) and that auth_time shows a fresh login (step 6).
func (c *CompleteAuthorizationCommand) verifyReauthClaims(
	ctx context.Context, userID uuid.UUID, provider string, claims IdPClaims,
	auth ssoauthorization.SSOAuthorization,
) error {
	identity, err := c.identityRepo.FindByUserIDAndProvider(ctx, userID, provider)
	if errors.Is(err, useridentity.ErrUserIdentityNotFound) {
		return ErrReauthIdentityMismatch
	}
	if err != nil {
		return fmt.Errorf("find identity for reauth: %w", err)
	}
	if identity.Subject() != claims.Subject {
		return ErrReauthIdentityMismatch
	}

	threshold := auth.CreatedAt().Add(-1 * time.Minute)
	if claims.AuthTime == nil || claims.AuthTime.Before(threshold) {
		return ErrReauthStale
	}
	return nil
}

// markReauthenticated locks the users row, re-checks that the user still has
// no password, and sets the session's reauthenticated_at (step 7). The lock
// guards against a password set or account deletion during the IdP round-trip.
func (c *CompleteAuthorizationCommand) markReauthenticated(
	ctx context.Context, userID uuid.UUID, sess session.Session, now time.Time,
) error {
	return c.tx.RunInTx(ctx, func(ctx context.Context) error {
		locked, err := c.userRepo.FindByIDForUpdate(ctx, userID)
		if errors.Is(err, user.ErrUserNotFound) {
			return ErrReauthUnauthorized
		}
		if err != nil {
			return fmt.Errorf("lock user for reauth: %w", err)
		}
		if locked.HasPassword() {
			return ErrReauthPasswordSet
		}
		if err := c.sessionRepo.Update(ctx, sess.MarkReauthenticated(now)); err != nil {
			if errors.Is(err, session.ErrSessionNotFound) {
				return ErrReauthUnauthorized
			}
			return fmt.Errorf("update session for reauth: %w", err)
		}
		return nil
	})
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
// in a transaction. The purpose is returned even on failure so the caller can
// record it in the correct metric (SPEC-014).
// The row lock serializes concurrent callbacks for the same state, so the
// second one finds no record (one-shot).
func (c *CompleteAuthorizationCommand) consumeAuthorization(
	ctx context.Context, provider, state string, now time.Time,
) (ssoauthorization.SSOAuthorization, ssoauthorization.Purpose, error) {
	var auth ssoauthorization.SSOAuthorization
	var purpose ssoauthorization.Purpose
	if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		stateHash := ssoauthorization.NewState(state).Hash()
		a, err := c.authRepo.FindByStateHashForUpdate(ctx, stateHash)
		if err != nil {
			return fmt.Errorf("find authorization: %w", err)
		}
		// Capture the purpose before Verify so it is available even on rollback
		// for metric routing (SPEC-014).
		purpose = a.Purpose()
		if err := a.Verify(provider, now); err != nil {
			// Returning the error rolls the transaction back (SPEC-012).
			return err
		}
		if err := c.authRepo.Delete(ctx, stateHash); err != nil {
			return fmt.Errorf("delete authorization: %w", err)
		}
		auth = a
		return nil
	}); err != nil {
		return nil, purpose, err
	}
	return auth, purpose, nil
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
	// Issued as password until #686 records sso; that is the stricter side
	// for disabling two-factor authentication.
	if _, err := c.sessionRepo.Create(
		ctx, u.ID(), token.Hash(), session.ExpiresAt(now), session.IssuedViaPassword,
	); err != nil {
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
	// Issued as password until #686 records sso; that is the stricter side
	// for disabling two-factor authentication.
	if _, err := c.sessionRepo.Create(
		ctx, u.ID(), token.Hash(), session.ExpiresAt(now), session.IssuedViaPassword,
	); err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("create session: %w", err)
	}
	return CompleteAuthorizationOutput{Status: StatusLoggedIn, SessionToken: token}, nil
}
