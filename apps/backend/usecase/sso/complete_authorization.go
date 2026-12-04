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

// idpExchangeTimeout is the per-call budget for IdP traffic (SPEC-012).
const idpExchangeTimeout = 2 * time.Second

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
	exchangeCtx, cancel := context.WithTimeout(ctx, idpExchangeTimeout)
	defer cancel()
	claims, err := idp.ExchangeCode(exchangeCtx, in.Code, auth.CodeVerifier(), auth.Nonce())
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("%w: %w", ErrIdentityProviderFailed, err)
	}

	// Step 5: check if the IdP account is already linked (outside tx).
	identity, linked, err := c.checkIdentityLinked(ctx, in.Provider, claims.Subject)
	if err != nil {
		return CompleteAuthorizationOutput{}, err
	}
	if linked {
		// Already linked → log in directly (no email/verified check per SPEC-012).
		// FindByID is outside a transaction: locked accounts still get a session
		// and the users row is never modified (SPEC-012).
		return c.issueSessionForUser(ctx, identity.UserID(), now)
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
// in a transaction. The record is deleted even when Verify fails so that it
// cannot be replayed (one-shot, SPEC-012).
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
			// Delete even on failure so the record is not retried (one-shot).
			_ = c.authRepo.Delete(ctx, stateHash) //nolint:errcheck // best-effort cleanup; original error takes precedence
			return err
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

// issueSessionForUser finds the user by ID and creates a session. It is
// intentionally called outside any transaction so that a locked account still
// gets a session and the users row is never modified (SPEC-012).
func (c *CompleteAuthorizationCommand) issueSessionForUser(
	ctx context.Context, userID uuid.UUID, now time.Time,
) (CompleteAuthorizationOutput, error) {
	u, err := c.userRepo.FindByID(ctx, userID)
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
		return CompleteAuthorizationOutput{}, fmt.Errorf("%w: %w", ErrIdentityProviderFailed, err)
	}
	identity, err := useridentity.New(u.ID(), provider, subject, now)
	if err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("create identity: %w", err)
	}
	if err := c.identityRepo.Create(ctx, identity); err != nil {
		return CompleteAuthorizationOutput{}, fmt.Errorf("%w: %w", ErrIdentityProviderFailed, err)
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
