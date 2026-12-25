package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const freeBusyLinksTable = "free_busy_links"

var errFreeBusyDateNull = errors.New("stored free/busy link date is NULL")

type freeBusyLinkRepository struct {
	baseRepository
}

// NewFreeBusyLinkRepository returns a freebusylink.Repository backed by PostgreSQL.
func NewFreeBusyLinkRepository(pool *pgxpool.Pool, tp trace.TracerProvider) freebusylink.Repository {
	return &freeBusyLinkRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *freeBusyLinkRepository) Create(
	ctx context.Context, l freebusylink.FreeBusyLink,
) (freebusylink.FreeBusyLink, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("insert free busy link: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", freeBusyLinksTable)
	row, err := q.InsertFreeBusyLink(spanCtx, query.InsertFreeBusyLinkParams{
		ID:            toPgUUID(l.ID()),
		UserID:        toPgUUID(l.UserID()),
		TokenHash:     l.TokenHash().String(),
		RecipientNote: l.RecipientNote().String(),
		StartDate:     freeBusyDateOf(l.StartDate()),
		EndDate:       freeBusyDateOf(l.EndDate()),
		WeekdayMask:   int16(l.Weekdays().Mask()),
		StartMinute:   int16(l.TimeWindow().StartMinute()),
		EndMinute:     int16(l.TimeWindow().EndMinute()),
		Timezone:      l.Timezone().Name(),
		ExpiresAt:     pgtype.Timestamptz{Time: l.ExpiresAt(), Valid: true},
		CreatedAt:     pgtype.Timestamptz{Time: l.CreatedAt(), Valid: true},
	})
	endDBSpan(span, err)
	if err != nil {
		return nil, fmt.Errorf("insert free busy link: %w", err)
	}
	return freeBusyLinkFromRow(row)
}

func (r *freeBusyLinkRepository) ListActiveByUser(
	ctx context.Context, userID uuid.UUID, now time.Time,
) ([]freebusylink.FreeBusyLink, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", freeBusyLinksTable)
	rows, err := r.querier(spanCtx).ListActiveFreeBusyLinksByUser(spanCtx, query.ListActiveFreeBusyLinksByUserParams{
		UserID: toPgUUID(userID),
		Now:    pgtype.Timestamptz{Time: now, Valid: true},
	})
	endDBSpan(span, err)
	if err != nil {
		return nil, fmt.Errorf("list active free busy links: %w", err)
	}
	links := make([]freebusylink.FreeBusyLink, len(rows))
	for i, row := range rows {
		if links[i], err = freeBusyLinkFromRow(row); err != nil {
			return nil, err
		}
	}
	return links, nil
}

func (r *freeBusyLinkRepository) DeleteByUser(ctx context.Context, id, userID uuid.UUID) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete free busy link: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", freeBusyLinksTable)
	n, err := q.DeleteFreeBusyLinkByUser(spanCtx, query.DeleteFreeBusyLinkByUserParams{
		ID:     toPgUUID(id),
		UserID: toPgUUID(userID),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete free busy link: %w", err)
	}
	if n == 0 {
		return freebusylink.ErrFreeBusyLinkNotFound
	}
	return nil
}

func (r *freeBusyLinkRepository) FindByTokenHash(
	ctx context.Context, hash freebusylink.TokenHash,
) (freebusylink.FreeBusyLink, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", freeBusyLinksTable)
	row, err := r.querier(spanCtx).FindFreeBusyLinkByTokenHash(spanCtx, hash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, freebusylink.ErrFreeBusyLinkNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find free busy link by token hash: %w", mappedErr)
	}
	return freeBusyLinkFromRow(row)
}

func freeBusyLinkFromRow(row query.FreeBusyLink) (freebusylink.FreeBusyLink, error) {
	start, err := freeBusyLocalDateOf(row.StartDate)
	if err != nil {
		return nil, fmt.Errorf("reconstruct free busy link: start_date: %w", err)
	}
	end, err := freeBusyLocalDateOf(row.EndDate)
	if err != nil {
		return nil, fmt.Errorf("reconstruct free busy link: end_date: %w", err)
	}
	l, err := freebusylink.Restore(freebusylink.RestoreParams{
		ID:            uuid.UUID(row.ID.Bytes),
		UserID:        uuid.UUID(row.UserID.Bytes),
		TokenHash:     freebusylink.NewTokenHash(row.TokenHash),
		RecipientNote: row.RecipientNote,
		StartDate:     start,
		EndDate:       end,
		WeekdayMask:   int(row.WeekdayMask),
		StartMinute:   int(row.StartMinute),
		EndMinute:     int(row.EndMinute),
		Timezone:      row.Timezone,
		ExpiresAt:     row.ExpiresAt.Time,
		CreatedAt:     row.CreatedAt.Time,
	})
	if err != nil {
		return nil, fmt.Errorf("reconstruct free busy link: %w", err)
	}
	return l, nil
}

func freeBusyDateOf(d freebusylink.LocalDate) pgtype.Date {
	return pgtype.Date{Time: time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

func freeBusyLocalDateOf(d pgtype.Date) (freebusylink.LocalDate, error) {
	if !d.Valid {
		return freebusylink.LocalDate{}, errFreeBusyDateNull
	}
	return freebusylink.NewLocalDate(d.Time.Year(), d.Time.Month(), d.Time.Day())
}
