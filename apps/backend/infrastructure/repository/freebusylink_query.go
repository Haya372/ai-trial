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

type freeBusyLinkQueryRepository struct {
	baseRepository
}

func NewFreeBusyLinkQueryRepository(pool *pgxpool.Pool, tp trace.TracerProvider) freebusylinkuc.LinkQueryService {
	return &freeBusyLinkQueryRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *freeBusyLinkQueryRepository) ListActiveByUser(
	ctx context.Context, userID uuid.UUID, now time.Time,
) ([]freebusylinkuc.LinkReadModel, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", freeBusyLinksTable)
	rows, err := r.querier(spanCtx).ListActiveFreeBusyLinksByUser(spanCtx, query.ListActiveFreeBusyLinksByUserParams{
		UserID: toPgUUID(userID),
		Now:    pgtype.Timestamptz{Time: now, Valid: true},
	})
	endDBSpan(span, err)
	if err != nil {
		return nil, fmt.Errorf("list active free busy links: %w", err)
	}
	links := make([]freebusylinkuc.LinkReadModel, len(rows))
	for i, row := range rows {
		// Restoring through the domain reuses its checks of the stored values
		// and its mask-to-ISO conversion of the weekdays.
		l, err := freeBusyLinkFromRow(row)
		if err != nil {
			return nil, err
		}
		links[i] = freebusylinkuc.LinkReadModel{
			ID:            l.ID(),
			RecipientNote: l.RecipientNote().String(),
			StartDate:     l.StartDate(),
			EndDate:       l.EndDate(),
			Weekdays:      l.Weekdays().ISO(),
			StartMinute:   l.TimeWindow().StartMinute(),
			EndMinute:     l.TimeWindow().EndMinute(),
			Timezone:      l.Timezone().Name(),
			ExpiresAt:     l.ExpiresAt(),
			CreatedAt:     l.CreatedAt(),
		}
	}
	return links, nil
}

type freeBusyLinkViewQueryRepository struct {
	baseRepository
}

func NewFreeBusyLinkViewQueryRepository(
	pool *pgxpool.Pool, tp trace.TracerProvider,
) freebusylinkuc.ViewLinkQueryService {
	return &freeBusyLinkViewQueryRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *freeBusyLinkViewQueryRepository) FindViewByTokenHash(
	ctx context.Context, hash freebusylink.TokenHash,
) (freebusylinkuc.ViewLinkReadModel, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", freeBusyLinksTable)
	row, err := r.querier(spanCtx).FindFreeBusyLinkViewByTokenHash(spanCtx, hash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, freebusylink.ErrFreeBusyLinkNotFound); notFound {
		if wasNoRows {
			return freebusylinkuc.ViewLinkReadModel{}, mappedErr
		}
		return freebusylinkuc.ViewLinkReadModel{}, fmt.Errorf("find free busy link view by token hash: %w", mappedErr)
	}
	l, err := freeBusyLinkFromRow(row.FreeBusyLink)
	if err != nil {
		return freebusylinkuc.ViewLinkReadModel{}, err
	}
	return freebusylinkuc.ViewLinkReadModel{Link: l, PublisherDisplayName: row.PublisherDisplayName}, nil
}
