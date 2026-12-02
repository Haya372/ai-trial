package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/eventsubscription"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

// isUniqueViolation reports whether err is a Postgres unique-constraint
// violation (SQLSTATE 23505), e.g. a duplicate (event_id, user_id) pair.
func isUniqueViolation(err error) bool {
	_, ok := uniqueViolationConstraint(err)
	return ok
}

// uniqueViolationConstraint returns the violated constraint's name when err
// is a unique-constraint violation, for tables with several unique indexes
// whose violations mean different things.
func uniqueViolationConstraint(err error) (string, bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return "", false
	}
	return pgErr.ConstraintName, true
}

func eventSubscriptionFromRow(row query.EventSubscription) eventsubscription.EventSubscription {
	return eventsubscription.New(
		uuid.UUID(row.ID.Bytes), uuid.UUID(row.EventID.Bytes), uuid.UUID(row.UserID.Bytes), row.CreatedAt.Time,
	)
}

const eventSubscriptionsTable = "event_subscriptions"

type eventSubscriptionRepository struct {
	baseRepository
}

// NewEventSubscriptionRepository returns an eventsubscription.Repository backed by PostgreSQL.
func NewEventSubscriptionRepository(pool *pgxpool.Pool, tp trace.TracerProvider) eventsubscription.Repository {
	return &eventSubscriptionRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *eventSubscriptionRepository) Create(
	ctx context.Context, s eventsubscription.EventSubscription,
) (eventsubscription.EventSubscription, error) {
	spanCtx, span := r.startDBSpan(ctx, "INSERT", eventSubscriptionsTable)
	row, err := r.querier(spanCtx).InsertEventSubscription(spanCtx, query.InsertEventSubscriptionParams{
		ID:      toPgUUID(s.ID()),
		EventID: toPgUUID(s.EventID()),
		UserID:  toPgUUID(s.UserID()),
	})
	endDBSpan(span, err)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, eventsubscription.ErrAlreadySubscribed
		}
		return nil, fmt.Errorf("insert event subscription: %w", err)
	}

	return eventSubscriptionFromRow(row), nil
}

func (r *eventSubscriptionRepository) FindByID(
	ctx context.Context, id uuid.UUID,
) (eventsubscription.EventSubscription, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", eventSubscriptionsTable)
	row, err := r.querier(spanCtx).FindEventSubscriptionByID(spanCtx, toPgUUID(id))
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, eventsubscription.ErrEventSubscriptionNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find event subscription by id: %w", mappedErr)
	}

	return eventSubscriptionFromRow(row), nil
}

func (r *eventSubscriptionRepository) FindByEventAndUserID(
	ctx context.Context, eventID, userID uuid.UUID,
) (eventsubscription.EventSubscription, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", eventSubscriptionsTable)
	params := query.FindEventSubscriptionByEventAndUserIDParams{
		EventID: toPgUUID(eventID),
		UserID:  toPgUUID(userID),
	}
	row, err := r.querier(spanCtx).FindEventSubscriptionByEventAndUserID(spanCtx, params)
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, eventsubscription.ErrEventSubscriptionNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find event subscription by event and user id: %w", mappedErr)
	}

	return eventSubscriptionFromRow(row), nil
}

func (r *eventSubscriptionRepository) ListByUserID(
	ctx context.Context, userID uuid.UUID,
) ([]eventsubscription.EventSubscription, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", eventSubscriptionsTable)
	rows, err := r.querier(spanCtx).ListEventSubscriptionsByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return nil, fmt.Errorf("list event subscriptions by user id: %w", err)
	}

	result := make([]eventsubscription.EventSubscription, 0, len(rows))
	for _, row := range rows {
		result = append(result, eventSubscriptionFromRow(row))
	}
	return result, nil
}

func (r *eventSubscriptionRepository) Delete(ctx context.Context, id uuid.UUID) error {
	spanCtx, span := r.startDBSpan(ctx, "DELETE", eventSubscriptionsTable)
	err := r.querier(spanCtx).DeleteEventSubscription(spanCtx, toPgUUID(id))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete event subscription: %w", err)
	}
	return nil
}
