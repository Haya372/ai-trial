package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const ssoAuthorizationsTable = "sso_authorizations"

type ssoAuthorizationRepository struct {
	baseRepository
}

func NewSSOAuthorizationRepository(pool *pgxpool.Pool, tp trace.TracerProvider) ssoauthorization.Repository {
	return &ssoAuthorizationRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func ssoAuthorizationFromRow(row query.SsoAuthorization) (ssoauthorization.SSOAuthorization, error) {
	var userID *uuid.UUID
	if row.UserID.Valid {
		id := uuid.UUID(row.UserID.Bytes)
		userID = &id
	}
	return ssoauthorization.Restore(ssoauthorization.RestoreParams{
		StateHash:    ssoauthorization.NewStateHash(row.StateHash),
		Provider:     row.Provider,
		CodeVerifier: row.CodeVerifier,
		Nonce:        row.Nonce,
		Purpose:      ssoauthorization.Purpose(row.Purpose),
		UserID:       userID,
		ExpiresAt:    row.ExpiresAt.Time,
		CreatedAt:    row.CreatedAt.Time,
	})
}

func (r *ssoAuthorizationRepository) Create(ctx context.Context, a ssoauthorization.SSOAuthorization) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("create sso authorization: %w", err)
	}
	userID, hasUserID := a.UserID()
	spanCtx, span := r.startDBSpan(ctx, "INSERT", ssoAuthorizationsTable)
	err = q.InsertSSOAuthorization(spanCtx, query.InsertSSOAuthorizationParams{
		StateHash:    a.StateHash().String(),
		Provider:     a.Provider(),
		CodeVerifier: a.CodeVerifier(),
		Nonce:        a.Nonce(),
		ExpiresAt:    toPgTimestamptz(a.ExpiresAt(), true),
		CreatedAt:    toPgTimestamptz(a.CreatedAt(), true),
		Purpose:      string(a.Purpose()),
		UserID:       pgtype.UUID{Bytes: userID, Valid: hasUserID},
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("create sso authorization: %w", err)
	}
	return nil
}

func (r *ssoAuthorizationRepository) FindByStateHashForUpdate(
	ctx context.Context, stateHash ssoauthorization.StateHash,
) (ssoauthorization.SSOAuthorization, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("find sso authorization for update: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", ssoAuthorizationsTable)
	row, err := q.FindSSOAuthorizationByStateHashForUpdate(spanCtx, stateHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, ssoauthorization.ErrSSOAuthorizationNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find sso authorization for update: %w", mappedErr)
	}
	return ssoAuthorizationFromRow(row)
}

func (r *ssoAuthorizationRepository) Delete(ctx context.Context, stateHash ssoauthorization.StateHash) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete sso authorization: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", ssoAuthorizationsTable)
	err = q.DeleteSSOAuthorization(spanCtx, stateHash.String())
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete sso authorization: %w", err)
	}
	return nil
}
