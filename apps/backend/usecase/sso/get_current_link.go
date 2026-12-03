package sso

import (
	"context"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type GetCurrentLinkOutput struct {
	Email user.Email
}

type GetCurrentLinkQuery struct {
	repo  ssolinkrequest.Repository
	clock usecase.Clock
}

func NewGetCurrentLinkQuery(r ssolinkrequest.Repository, c usecase.Clock) *GetCurrentLinkQuery {
	return &GetCurrentLinkQuery{repo: r, clock: c}
}

// Execute needs no join with users: deleting a user cascades to its link
// request, so a deleted user already surfaces as ErrSSOLinkRequestNotFound
// (SPEC-012 answers both with 410).
func (q *GetCurrentLinkQuery) Execute(ctx context.Context, token ssolinkrequest.Token) (GetCurrentLinkOutput, error) {
	req, err := q.repo.FindByTokenHash(ctx, token.Hash())
	if err != nil {
		return GetCurrentLinkOutput{}, fmt.Errorf("find sso link request: %w", err)
	}
	if req.IsExpired(q.clock.Now()) {
		return GetCurrentLinkOutput{}, ssolinkrequest.ErrSSOLinkRequestExpired
	}
	return GetCurrentLinkOutput{Email: req.Email()}, nil
}
