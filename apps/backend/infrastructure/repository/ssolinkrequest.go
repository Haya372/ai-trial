package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const ssoLinkRequestsTable = "sso_link_requests"

type ssoLinkRequestRepository struct {
	baseRepository
}

func NewSSOLinkRequestRepository(pool *pgxpool.Pool, tp trace.TracerProvider) ssolinkrequest.Repository {
	return &ssoLinkRequestRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func ssoLinkRequestFromRow(row query.SsoLinkRequest) (ssolinkrequest.SSOLinkRequest, error) {
	userID := uuid.UUID(row.UserID.Bytes)
	email, err := user.NewEmail(row.Email)
	if err != nil {
		return nil, fmt.Errorf("restore sso link request email (user %s): %w", userID, err)
	}
	return ssolinkrequest.Restore(ssolinkrequest.RestoreParams{
		TokenHash: ssolinkrequest.NewTokenHash(row.TokenHash),
		UserID:    userID,
		Provider:  row.Provider,
		Subject:   row.Subject,
		Email:     email,
		ExpiresAt: row.ExpiresAt.Time,
		CreatedAt: row.CreatedAt.Time,
	})
}

func (r *ssoLinkRequestRepository) ReplaceForUser(ctx context.Context, req ssolinkrequest.SSOLinkRequest) error {
	// Outside a transaction a failed insert would leave the user's previous
	// request already deleted, and concurrent replacements could race into
	// the unique user_id index.
	if _, ok := db.GetTx(ctx); !ok {
		return fmt.Errorf("replace sso link request: %w", errNoTransaction)
	}

	spanCtx, span := r.startDBSpan(ctx, "DELETE", ssoLinkRequestsTable)
	err := r.querier(spanCtx).DeleteSSOLinkRequestsByUserID(spanCtx, toPgUUID(req.UserID()))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("replace sso link request: delete existing: %w", err)
	}

	spanCtx, span = r.startDBSpan(ctx, "INSERT", ssoLinkRequestsTable)
	err = r.querier(spanCtx).InsertSSOLinkRequest(spanCtx, query.InsertSSOLinkRequestParams{
		TokenHash: req.TokenHash().String(),
		UserID:    toPgUUID(req.UserID()),
		Provider:  req.Provider(),
		Subject:   req.Subject(),
		Email:     string(req.Email()),
		ExpiresAt: toPgTimestamptz(req.ExpiresAt(), true),
		CreatedAt: toPgTimestamptz(req.CreatedAt(), true),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("replace sso link request: insert: %w", err)
	}
	return nil
}

func (r *ssoLinkRequestRepository) FindByTokenHash(
	ctx context.Context, tokenHash ssolinkrequest.TokenHash,
) (ssolinkrequest.SSOLinkRequest, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", ssoLinkRequestsTable)
	row, err := r.querier(spanCtx).FindSSOLinkRequestByTokenHash(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, ssolinkrequest.ErrSSOLinkRequestNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find sso link request: %w", mappedErr)
	}
	return ssoLinkRequestFromRow(row)
}

func (r *ssoLinkRequestRepository) FindByTokenHashForUpdate(
	ctx context.Context, tokenHash ssolinkrequest.TokenHash,
) (ssolinkrequest.SSOLinkRequest, error) {
	// Without a transaction the row lock would be released as soon as the
	// statement finished, letting concurrent link confirmations both proceed.
	if _, ok := db.GetTx(ctx); !ok {
		return nil, fmt.Errorf("find sso link request for update: %w", errNoTransaction)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", ssoLinkRequestsTable)
	row, err := r.querier(spanCtx).FindSSOLinkRequestByTokenHashForUpdate(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, ssolinkrequest.ErrSSOLinkRequestNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find sso link request for update: %w", mappedErr)
	}
	return ssoLinkRequestFromRow(row)
}

func (r *ssoLinkRequestRepository) DeleteByTokenHash(ctx context.Context, tokenHash ssolinkrequest.TokenHash) error {
	spanCtx, span := r.startDBSpan(ctx, "DELETE", ssoLinkRequestsTable)
	err := r.querier(spanCtx).DeleteSSOLinkRequestByTokenHash(spanCtx, tokenHash.String())
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete sso link request: %w", err)
	}
	return nil
}
