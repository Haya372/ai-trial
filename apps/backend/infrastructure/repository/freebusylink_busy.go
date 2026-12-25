package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
)

type freeBusyQueryRepository struct {
	baseRepository
}

// NewFreeBusyQueryRepository returns a freebusylinkuc.BusyQueryService backed
// by PostgreSQL.
func NewFreeBusyQueryRepository(pool *pgxpool.Pool, tp trace.TracerProvider) freebusylinkuc.BusyQueryService {
	return &freeBusyQueryRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *freeBusyQueryRepository) ListBusyIntervals(
	ctx context.Context, userID uuid.UUID, from, to time.Time,
) ([]freebusylink.Interval, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", eventsTable)
	rows, err := r.querier(spanCtx).ListBusyIntervalsByUser(spanCtx, query.ListBusyIntervalsByUserParams{
		UserID: toPgUUID(userID),
		FromAt: pgtype.Timestamptz{Time: from, Valid: true},
		ToAt:   pgtype.Timestamptz{Time: to, Valid: true},
	})
	endDBSpan(span, err)
	if err != nil {
		return nil, fmt.Errorf("list busy intervals: %w", err)
	}
	intervals := make([]freebusylink.Interval, len(rows))
	for i, row := range rows {
		intervals[i] = freebusylink.Interval{StartAt: row.StartAt.Time, EndAt: row.EndAt.Time}
	}
	return intervals, nil
}
