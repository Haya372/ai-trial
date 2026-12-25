package account

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type AccountReadModel struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	HasPassword bool
	// Identities are in the order they were linked.
	Identities []IdentityReadModel
	// TwoFactor is nil while two-factor authentication is disabled.
	TwoFactor *TwoFactorReadModel
}

type TwoFactorReadModel struct {
	EnabledAt             time.Time
	RecoveryCodeRemaining int
}

type IdentityReadModel struct {
	Provider string
	LinkedAt time.Time
}

type GetAccountOutput struct {
	Account AccountReadModel
	// ReauthenticatedUntil is nil unless the session is reauthenticated now.
	ReauthenticatedUntil *time.Time
	SessionIssuedVia     session.IssuedVia
}

type GetAccountQuery struct {
	queryService QueryService
	clock        usecase.Clock
}

func NewGetAccountQuery(s QueryService, c usecase.Clock) *GetAccountQuery {
	return &GetAccountQuery{queryService: s, clock: c}
}

func (q *GetAccountQuery) Execute(ctx context.Context, sess session.Session) (GetAccountOutput, error) {
	a, err := q.queryService.FindByUserID(ctx, sess.UserID())
	if err != nil {
		return GetAccountOutput{}, fmt.Errorf("get account: %w", err)
	}
	return GetAccountOutput{
		Account:              a,
		ReauthenticatedUntil: sess.ReauthenticatedUntil(q.clock.Now()),
		SessionIssuedVia:     sess.IssuedVia(),
	}, nil
}
