package sso

import (
	"context"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type CurrentLinkReadModel struct {
	Email     user.Email
	ExpiresAt time.Time
	// TwoFactorEnabled is about the account to link, not the IdP account.
	TwoFactorEnabled bool
}

type LinkQueryService interface {
	// FindByTokenHash returns ssolinkrequest.ErrSSOLinkRequestNotFound when
	// the request is absent.
	FindByTokenHash(ctx context.Context, h ssolinkrequest.TokenHash) (CurrentLinkReadModel, error)
}

type GetCurrentLinkOutput struct {
	Email            user.Email
	TwoFactorEnabled bool
}

type GetCurrentLinkQuery struct {
	queryService LinkQueryService
	clock        usecase.Clock
}

func NewGetCurrentLinkQuery(s LinkQueryService, c usecase.Clock) *GetCurrentLinkQuery {
	return &GetCurrentLinkQuery{queryService: s, clock: c}
}

// Execute needs no check for a deleted user: deleting a user cascades to its
// link request, so a deleted user already surfaces as
// ErrSSOLinkRequestNotFound (SPEC-012 answers both with 410).
func (q *GetCurrentLinkQuery) Execute(ctx context.Context, token ssolinkrequest.Token) (GetCurrentLinkOutput, error) {
	m, err := q.queryService.FindByTokenHash(ctx, token.Hash())
	if err != nil {
		return GetCurrentLinkOutput{}, fmt.Errorf("get current sso link: %w", err)
	}
	// Same boundary as SSOLinkRequest.IsExpired, which the link confirmation
	// uses, so the page and the confirmation agree on expiry.
	if !q.clock.Now().Before(m.ExpiresAt) {
		return GetCurrentLinkOutput{}, ssolinkrequest.ErrSSOLinkRequestExpired
	}
	return GetCurrentLinkOutput{Email: m.Email, TwoFactorEnabled: m.TwoFactorEnabled}, nil
}
