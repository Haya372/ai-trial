package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const ssoAuthorizationsTable = "sso_authorizations"

var errUnsupportedPurpose = errors.New("sso authorization purpose cannot be stored")

type ssoAuthorizationRepository struct {
	baseRepository
}

func NewSSOAuthorizationRepository(pool *pgxpool.Pool, tp trace.TracerProvider) ssoauthorization.Repository {
	return &ssoAuthorizationRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func ssoAuthorizationFromRow(row query.SsoAuthorization) (ssoauthorization.SSOAuthorization, error) {
	return ssoauthorization.Restore(ssoauthorization.RestoreParams{
		StateHash:    ssoauthorization.NewStateHash(row.StateHash),
		Provider:     row.Provider,
		CodeVerifier: row.CodeVerifier,
		Nonce:        row.Nonce,
		// The table has no purpose column until #607, so every row is a
		// login request.
		Purpose:   ssoauthorization.PurposeLogin,
		ExpiresAt: row.ExpiresAt.Time,
		CreatedAt: row.CreatedAt.Time,
	})
}

func (r *ssoAuthorizationRepository) Create(ctx context.Context, a ssoauthorization.SSOAuthorization) error {
	// Until #607 adds the purpose column, any other purpose would be read back
	// as a login request.
	if a.Purpose() != ssoauthorization.PurposeLogin {
		return fmt.Errorf("create sso authorization: %w: %q", errUnsupportedPurpose, a.Purpose())
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", ssoAuthorizationsTable)
	err := r.querier(spanCtx).InsertSSOAuthorization(spanCtx, query.InsertSSOAuthorizationParams{
		StateHash:    a.StateHash().String(),
		Provider:     a.Provider(),
		CodeVerifier: a.CodeVerifier(),
		Nonce:        a.Nonce(),
		ExpiresAt:    toPgTimestamptz(a.ExpiresAt(), true),
		CreatedAt:    toPgTimestamptz(a.CreatedAt(), true),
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
	// Without a transaction the row lock would be released as soon as the
	// statement finished, letting concurrent callbacks both use the state.
	if _, ok := db.GetTx(ctx); !ok {
		return nil, fmt.Errorf("find sso authorization for update: %w", errNoTransaction)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", ssoAuthorizationsTable)
	row, err := r.querier(spanCtx).FindSSOAuthorizationByStateHashForUpdate(spanCtx, stateHash.String())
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
	spanCtx, span := r.startDBSpan(ctx, "DELETE", ssoAuthorizationsTable)
	err := r.querier(spanCtx).DeleteSSOAuthorization(spanCtx, stateHash.String())
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete sso authorization: %w", err)
	}
	return nil
}
