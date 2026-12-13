package repository

import (
	"context"
	"errors"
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

var errInvalidStoredSSOLinkRequestEmail = errors.New("restore sso link request: stored email is not a valid email")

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
		// Not wrapped: the cause is a DomainError whose code, INVALID_FORMAT,
		// is shared with client-input errors, so a handler mapping that code
		// would answer this server-side fault as a 400.
		return nil, fmt.Errorf("%w (user %s)", errInvalidStoredSSOLinkRequestEmail, userID)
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
	// An upsert rather than DELETE + INSERT: replacing an existing row leaves
	// user_id unchanged, so the foreign key is not rechecked and no lock on the
	// users row is taken while the request row is held. The link confirmation
	// locks users first and the request row second (SPEC-012), so the
	// DELETE + INSERT order would deadlock against it.
	spanCtx, span := r.startDBSpan(ctx, "INSERT", ssoLinkRequestsTable)
	err := r.querier(spanCtx).UpsertSSOLinkRequestForUser(spanCtx, query.UpsertSSOLinkRequestForUserParams{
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
		return fmt.Errorf("replace sso link request: %w", err)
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

func (r *ssoLinkRequestRepository) DeleteByUserID(ctx context.Context, userID uuid.UUID) error {
	// Outside a transaction the deletion would not commit together with the
	// change that invalidates the request.
	if _, ok := db.GetTx(ctx); !ok {
		return fmt.Errorf("delete sso link requests by user: %w", errNoTransaction)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", ssoLinkRequestsTable)
	err := r.querier(spanCtx).DeleteSSOLinkRequestsByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete sso link requests by user: %w", err)
	}
	return nil
}
