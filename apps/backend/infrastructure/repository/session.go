package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/session"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const sessionsTable = "sessions"

type sessionRepository struct {
	baseRepository
}

func NewSessionRepository(pool *pgxpool.Pool, tp trace.TracerProvider) session.Repository {
	return &sessionRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *sessionRepository) Create(
	ctx context.Context, userID uuid.UUID, tokenHash session.TokenHash, expiresAt time.Time,
	issuedVia session.IssuedVia,
) (session.Session, error) {
	// The column has no CHECK constraint (ADR-019), so reject an unknown
	// value before it is stored.
	if _, err := session.NewIssuedVia(string(issuedVia)); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", sessionsTable)
	row, err := q.InsertSession(spanCtx, query.InsertSessionParams{
		UserID:    toPgUUID(userID),
		TokenHash: tokenHash.String(),
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
		IssuedVia: string(issuedVia),
	})
	endDBSpan(span, err)
	if err != nil {
		return nil, err
	}
	return session.New(
		uuid.UUID(row.ID.Bytes), uuid.UUID(row.UserID.Bytes), row.ExpiresAt.Time, session.IssuedVia(row.IssuedVia),
	)
}

func (r *sessionRepository) FindActiveByTokenHash(
	ctx context.Context, tokenHash session.TokenHash,
) (session.Session, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", sessionsTable)
	row, err := r.querier(spanCtx).FindActiveSessionByTokenHash(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, _, err := checkNotFound(err, nil); notFound {
		return nil, err
	}
	return session.Restore(session.RestoreParams{
		ID:                uuid.UUID(row.ID.Bytes),
		UserID:            uuid.UUID(row.UserID.Bytes),
		ExpiresAt:         row.ExpiresAt.Time,
		ReauthenticatedAt: fromPgTimestamptz(row.ReauthenticatedAt),
		IssuedVia:         session.IssuedVia(row.IssuedVia),
	})
}

func (r *sessionRepository) Update(ctx context.Context, s session.Session) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("update session: %w", err)
	}
	reauthenticatedAt := s.ReauthenticatedAt()
	spanCtx, span := r.startDBSpan(ctx, "UPDATE", sessionsTable)
	rows, err := q.UpdateSession(spanCtx, query.UpdateSessionParams{
		ID:                toPgUUID(s.ID()),
		ReauthenticatedAt: toPgTimestamptz(derefTime(reauthenticatedAt), reauthenticatedAt != nil),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("update session: %w", err)
	}
	if rows == 0 {
		return session.ErrSessionNotFound
	}
	return nil
}

func (r *sessionRepository) ExistsByID(ctx context.Context, id uuid.UUID) (bool, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", sessionsTable)
	exists, err := r.querier(spanCtx).SessionExistsByID(spanCtx, toPgUUID(id))
	endDBSpan(span, err)
	if err != nil {
		return false, fmt.Errorf("check session: %w", err)
	}
	return exists, nil
}

func (r *sessionRepository) LockByID(ctx context.Context, id uuid.UUID) (bool, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return false, fmt.Errorf("lock session: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", sessionsTable)
	ids, err := q.LockSessionByID(spanCtx, toPgUUID(id))
	endDBSpan(span, err)
	if err != nil {
		return false, fmt.Errorf("lock session: %w", err)
	}
	return len(ids) > 0, nil
}

func (r *sessionRepository) DeleteByTokenHash(ctx context.Context, tokenHash session.TokenHash) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", sessionsTable)
	err = q.DeleteSessionByTokenHash(spanCtx, tokenHash.String())
	endDBSpan(span, err)
	return err
}

func (r *sessionRepository) DeleteByUserID(ctx context.Context, userID uuid.UUID) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete sessions by user: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", sessionsTable)
	err = q.DeleteSessionsByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	return err
}

func (r *sessionRepository) DeleteOthersByUserID(ctx context.Context, userID, keepID uuid.UUID) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete other sessions: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", sessionsTable)
	err = q.DeleteOtherSessionsByUserID(spanCtx, query.DeleteOtherSessionsByUserIDParams{
		UserID: toPgUUID(userID),
		KeepID: toPgUUID(keepID),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete other sessions: %w", err)
	}
	return nil
}
