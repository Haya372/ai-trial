package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const twoFactorChallengesTable = "two_factor_challenges"

type twoFactorChallengeRepository struct {
	baseRepository
}

func NewTwoFactorChallengeRepository(pool *pgxpool.Pool, tp trace.TracerProvider) twofactorchallenge.Repository {
	return &twoFactorChallengeRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func twoFactorChallengeFromRow(row query.TwoFactorChallenge) (twofactorchallenge.TwoFactorChallenge, error) {
	return twofactorchallenge.Restore(twofactorchallenge.RestoreParams{
		TokenHash: twofactorchallenge.NewTokenHash(row.TokenHash),
		UserID:    uuid.UUID(row.UserID.Bytes),
		ExpiresAt: row.ExpiresAt.Time,
		CreatedAt: row.CreatedAt.Time,
	})
}

func (r *twoFactorChallengeRepository) FindByTokenHash(
	ctx context.Context,
	tokenHash twofactorchallenge.TokenHash,
) (twofactorchallenge.TwoFactorChallenge, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", twoFactorChallengesTable)
	row, err := r.querier(spanCtx).FindTwoFactorChallengeByTokenHash(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, twofactorchallenge.ErrTwoFactorChallengeNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find two-factor challenge: %w", mappedErr)
	}
	return twoFactorChallengeFromRow(row)
}

func (r *twoFactorChallengeRepository) FindByTokenHashForUpdate(
	ctx context.Context,
	tokenHash twofactorchallenge.TokenHash,
) (twofactorchallenge.TwoFactorChallenge, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("find two-factor challenge for update: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", twoFactorChallengesTable)
	row, err := q.FindTwoFactorChallengeByTokenHashForUpdate(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, twofactorchallenge.ErrTwoFactorChallengeNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find two-factor challenge for update: %w", mappedErr)
	}
	return twoFactorChallengeFromRow(row)
}

func (r *twoFactorChallengeRepository) Create(ctx context.Context, c twofactorchallenge.TwoFactorChallenge) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("create two-factor challenge: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", twoFactorChallengesTable)
	err = q.InsertTwoFactorChallenge(spanCtx, query.InsertTwoFactorChallengeParams{
		TokenHash: c.TokenHash().String(),
		UserID:    toPgUUID(c.UserID()),
		ExpiresAt: toPgTimestamptz(c.ExpiresAt(), true),
		CreatedAt: toPgTimestamptz(c.CreatedAt(), true),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("create two-factor challenge: %w", err)
	}
	return nil
}

func (r *twoFactorChallengeRepository) Delete(ctx context.Context, tokenHash twofactorchallenge.TokenHash) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete two-factor challenge: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", twoFactorChallengesTable)
	err = q.DeleteTwoFactorChallenge(spanCtx, tokenHash.String())
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete two-factor challenge: %w", err)
	}
	return nil
}

func (r *twoFactorChallengeRepository) DeleteByUserID(ctx context.Context, userID uuid.UUID) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete two-factor challenges by user: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", twoFactorChallengesTable)
	err = q.DeleteTwoFactorChallengesByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete two-factor challenges by user: %w", err)
	}
	return nil
}
