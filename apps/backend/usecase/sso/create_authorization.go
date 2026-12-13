package sso

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"time"

	"golang.org/x/oauth2"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

// persistTimeout bounds saving, and separately recording, once they no longer
// follow the request's cancellation.
const persistTimeout = 5 * time.Second

type CreateAuthorizationInput struct {
	Provider string
	ClientIP netip.Addr
	Purpose  ssoauthorization.Purpose // defaults to PurposeLogin when zero
	User     user.User                // required when Purpose == PurposeReauth
}

// CreateAuthorizationOutput carries the plaintext State for the sso_state
// cookie; it is never stored.
type CreateAuthorizationOutput struct {
	AuthorizationURL string
	State            ssoauthorization.State
}

type CreateAuthorizationCommand struct {
	registry *IdentityProviderRegistry
	repo     ssoauthorization.Repository
	tx       usecase.TransactionManager
	limiter  ratelimit.Limiter
	clock    usecase.Clock
	logger   *slog.Logger
}

func NewCreateAuthorizationCommand(
	registry *IdentityProviderRegistry,
	repo ssoauthorization.Repository,
	tx usecase.TransactionManager,
	limiter ratelimit.Limiter,
	clock usecase.Clock,
	logger *slog.Logger,
) *CreateAuthorizationCommand {
	return &CreateAuthorizationCommand{
		registry: registry, repo: repo, tx: tx, limiter: limiter, clock: clock, logger: logger,
	}
}

// Execute builds the authorization URL before saving, so a failing IdP leaves
// no row behind, and counts only saved requests toward the limit (SPEC-012).
func (c *CreateAuthorizationCommand) Execute(
	ctx context.Context, in CreateAuthorizationInput,
) (CreateAuthorizationOutput, error) {
	idp, err := c.registry.Get(in.Provider)
	if err != nil {
		return CreateAuthorizationOutput{}, err
	}

	now := c.clock.Now()
	key := ratelimit.IPKey(in.ClientIP)
	decision, err := c.limiter.Check(ctx, AuthorizationPolicy, key, now)
	if err != nil {
		return CreateAuthorizationOutput{}, fmt.Errorf("check sso authorization rate limit: %w", err)
	}
	if !decision.Allowed {
		return CreateAuthorizationOutput{}, &ratelimit.LimitExceededError{RetryAfter: decision.RetryAfter}
	}

	purpose, authz, state, err := issueAuthorization(in, now)
	if err != nil {
		return CreateAuthorizationOutput{}, err
	}

	idpCtx, cancel := context.WithTimeout(ctx, idpTimeout)
	defer cancel()
	opts := AuthorizationURLOptions{RequireFreshLogin: purpose == ssoauthorization.PurposeReauth}
	url, err := idp.BuildAuthorizationURL(idpCtx, state, authz.Nonce(), authz.CodeVerifier(), opts)
	if err != nil {
		// The handler maps this to 502 without logging it, so the IdP failure
		// is recorded here (observability-guidelines: external API failures).
		c.logger.ErrorContext(ctx, "build sso authorization url", "error", err, "provider", in.Provider)
		return CreateAuthorizationOutput{}, fmt.Errorf("%w: build authorization url: %w", ErrIdentityProviderFailed, err)
	}

	// Saving and recording ignore the client's cancellation: a client that
	// disconnects mid-save could otherwise leave a committed row whose Record
	// never runs, and so is never counted. The timeout keeps a stalled
	// database from holding the connection after the client has gone.
	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
	defer cancelSave()
	if err := c.tx.RunInTx(saveCtx, func(ctx context.Context) error {
		return c.repo.Create(ctx, authz)
	}); err != nil {
		return CreateAuthorizationOutput{}, fmt.Errorf("save sso authorization: %w", err)
	}

	// The row is already saved and cannot be taken back, so a failed Record
	// only gets logged (ADR-045 decision 8). Record gets its own timeout so a
	// slow save does not leave it too little time.
	recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
	defer cancelRecord()
	if err := c.limiter.Record(recordCtx, AuthorizationPolicy, key, now); err != nil {
		c.logger.ErrorContext(ctx, "record sso authorization rate limit", "error", err, "provider", in.Provider)
	}

	return CreateAuthorizationOutput{AuthorizationURL: url, State: state}, nil
}

// issueAuthorization resolves the purpose (login when omitted), rejects a
// reauth without a passwordless session user (SPEC-014), and issues the
// authorization for that purpose.
func issueAuthorization(
	in CreateAuthorizationInput, now time.Time,
) (ssoauthorization.Purpose, ssoauthorization.SSOAuthorization, ssoauthorization.State, error) {
	purpose := in.Purpose
	if purpose == "" {
		purpose = ssoauthorization.PurposeLogin
	}
	var (
		authz ssoauthorization.SSOAuthorization
		state ssoauthorization.State
		err   error
	)
	if purpose == ssoauthorization.PurposeReauth {
		if in.User == nil {
			return "", nil, ssoauthorization.State{}, ErrReauthRequiresSession
		}
		if in.User.HasPassword() {
			return "", nil, ssoauthorization.State{}, ErrReauthPasswordSet
		}
		authz, state, err = ssoauthorization.IssueForReauth(in.Provider, oauth2.GenerateVerifier(), in.User.ID(), now)
	} else {
		authz, state, err = ssoauthorization.Issue(in.Provider, oauth2.GenerateVerifier(), now)
	}
	if err != nil {
		return "", nil, ssoauthorization.State{}, fmt.Errorf("issue sso authorization: %w", err)
	}
	return purpose, authz, state, nil
}
