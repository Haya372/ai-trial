package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

type ssoLinkQueryRepository struct {
	baseRepository
}

func NewSSOLinkQueryRepository(pool *pgxpool.Pool, tp trace.TracerProvider) ssouc.LinkQueryService {
	return &ssoLinkQueryRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *ssoLinkQueryRepository) FindByTokenHash(
	ctx context.Context, tokenHash ssolinkrequest.TokenHash,
) (ssouc.CurrentLinkReadModel, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", ssoLinkRequestsTable)
	row, err := r.querier(spanCtx).FindCurrentSSOLinkByTokenHash(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, ssolinkrequest.ErrSSOLinkRequestNotFound); notFound {
		if wasNoRows {
			return ssouc.CurrentLinkReadModel{}, mappedErr
		}
		return ssouc.CurrentLinkReadModel{}, fmt.Errorf("find current sso link: %w", mappedErr)
	}
	email, err := user.NewEmail(row.Email)
	if err != nil {
		// The cause is not wrapped, for the same reason as ssoLinkRequestFromRow.
		return ssouc.CurrentLinkReadModel{}, fmt.Errorf("%w (user %s)",
			errInvalidStoredSSOLinkRequestEmail, uuid.UUID(row.UserID.Bytes))
	}
	return ssouc.CurrentLinkReadModel{
		Email:            email,
		ExpiresAt:        row.ExpiresAt.Time,
		TwoFactorEnabled: row.TwoFactorEnabled,
	}, nil
}
