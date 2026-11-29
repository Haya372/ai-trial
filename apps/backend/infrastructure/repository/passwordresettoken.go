package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const passwordResetTokensTable = "password_reset_tokens"

type passwordResetTokenRepository struct {
	baseRepository
}

func NewPasswordResetTokenRepository(pool *pgxpool.Pool, tp trace.TracerProvider) passwordresettoken.Repository {
	return &passwordResetTokenRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func passwordResetTokenFromRow(row query.PasswordResetToken) (passwordresettoken.PasswordResetToken, error) {
	return passwordresettoken.Restore(passwordresettoken.RestoreParams{
		ID:        uuid.UUID(row.ID.Bytes),
		UserID:    uuid.UUID(row.UserID.Bytes),
		TokenHash: passwordresettoken.NewTokenHash(row.TokenHash),
		ExpiresAt: row.ExpiresAt.Time,
		CreatedAt: row.CreatedAt.Time,
	})
}

func (r *passwordResetTokenRepository) DeleteByUserID(ctx context.Context, userID uuid.UUID) error {
	// The users-row lock that serializes reissues is held only until the
	// transaction ends; outside one, concurrent requests for the same user
	// would race between this delete and Create and hit the unique user_id.
	if _, ok := db.GetTx(ctx); !ok {
		return fmt.Errorf("delete password reset tokens by user: %w", errNoTransaction)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", passwordResetTokensTable)
	err := r.querier(spanCtx).DeletePasswordResetTokensByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete password reset tokens by user: %w", err)
	}
	return nil
}

func (r *passwordResetTokenRepository) Create(ctx context.Context, t passwordresettoken.PasswordResetToken) error {
	spanCtx, span := r.startDBSpan(ctx, "INSERT", passwordResetTokensTable)
	err := r.querier(spanCtx).InsertPasswordResetToken(spanCtx, query.InsertPasswordResetTokenParams{
		ID:        toPgUUID(t.ID()),
		UserID:    toPgUUID(t.UserID()),
		TokenHash: t.TokenHash().String(),
		ExpiresAt: toPgTimestamptz(t.ExpiresAt(), true),
		CreatedAt: toPgTimestamptz(t.CreatedAt(), true),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("create password reset token: %w", err)
	}
	return nil
}

func (r *passwordResetTokenRepository) FindByTokenHash(
	ctx context.Context, tokenHash passwordresettoken.TokenHash,
) (passwordresettoken.PasswordResetToken, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", passwordResetTokensTable)
	row, err := r.querier(spanCtx).FindPasswordResetTokenByTokenHash(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, passwordresettoken.ErrPasswordResetTokenNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find password reset token: %w", mappedErr)
	}
	return passwordResetTokenFromRow(row)
}

func (r *passwordResetTokenRepository) FindByTokenHashForUpdate(
	ctx context.Context, tokenHash passwordresettoken.TokenHash,
) (passwordresettoken.PasswordResetToken, error) {
	// Without a transaction the row lock would be released as soon as the
	// statement finished, silently defeating the serialization callers rely on.
	if _, ok := db.GetTx(ctx); !ok {
		return nil, fmt.Errorf("find password reset token for update: %w", errNoTransaction)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", passwordResetTokensTable)
	row, err := r.querier(spanCtx).FindPasswordResetTokenByTokenHashForUpdate(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, passwordresettoken.ErrPasswordResetTokenNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find password reset token for update: %w", mappedErr)
	}
	return passwordResetTokenFromRow(row)
}

func (r *passwordResetTokenRepository) Delete(ctx context.Context, id uuid.UUID) error {
	spanCtx, span := r.startDBSpan(ctx, "DELETE", passwordResetTokensTable)
	err := r.querier(spanCtx).DeletePasswordResetToken(spanCtx, toPgUUID(id))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete password reset token: %w", err)
	}
	return nil
}
