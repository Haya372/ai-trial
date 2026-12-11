package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const emailChangeRequestsTable = "email_change_requests"

type emailChangeRequestRepository struct {
	baseRepository
}

func NewEmailChangeRequestRepository(pool *pgxpool.Pool, tp trace.TracerProvider) emailchangerequest.Repository {
	return &emailChangeRequestRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func emailChangeRequestFromRow(row query.EmailChangeRequest) (emailchangerequest.EmailChangeRequest, error) {
	return emailchangerequest.Restore(emailchangerequest.RestoreParams{
		ID:        uuid.UUID(row.ID.Bytes),
		UserID:    uuid.UUID(row.UserID.Bytes),
		TokenHash: emailchangerequest.NewTokenHash(row.TokenHash),
		// Converted without user.NewEmail because Restore validates it.
		NewEmail:  user.Email(row.NewEmail),
		ExpiresAt: row.ExpiresAt.Time,
		CreatedAt: row.CreatedAt.Time,
	})
}

func (r *emailChangeRequestRepository) DeleteByUserID(ctx context.Context, userID uuid.UUID) error {
	// The users-row lock that serializes reissues is held only until the
	// transaction ends; outside one, concurrent requests for the same user
	// would race between this delete and Create and hit the unique user_id.
	if _, ok := db.GetTx(ctx); !ok {
		return fmt.Errorf("delete email change requests by user: %w", errNoTransaction)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", emailChangeRequestsTable)
	err := r.querier(spanCtx).DeleteEmailChangeRequestsByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete email change requests by user: %w", err)
	}
	return nil
}

func (r *emailChangeRequestRepository) Create(ctx context.Context, req emailchangerequest.EmailChangeRequest) error {
	spanCtx, span := r.startDBSpan(ctx, "INSERT", emailChangeRequestsTable)
	err := r.querier(spanCtx).InsertEmailChangeRequest(spanCtx, query.InsertEmailChangeRequestParams{
		ID:        toPgUUID(req.ID()),
		UserID:    toPgUUID(req.UserID()),
		TokenHash: req.TokenHash().String(),
		NewEmail:  string(req.NewEmail()),
		ExpiresAt: toPgTimestamptz(req.ExpiresAt(), true),
		CreatedAt: toPgTimestamptz(req.CreatedAt(), true),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("create email change request: %w", err)
	}
	return nil
}

func (r *emailChangeRequestRepository) FindByTokenHash(
	ctx context.Context, tokenHash emailchangerequest.TokenHash,
) (emailchangerequest.EmailChangeRequest, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", emailChangeRequestsTable)
	row, err := r.querier(spanCtx).FindEmailChangeRequestByTokenHash(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, emailchangerequest.ErrEmailChangeRequestNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find email change request: %w", mappedErr)
	}
	return emailChangeRequestFromRow(row)
}

func (r *emailChangeRequestRepository) FindByTokenHashForUpdate(
	ctx context.Context, tokenHash emailchangerequest.TokenHash,
) (emailchangerequest.EmailChangeRequest, error) {
	// Without a transaction the row lock would be released as soon as the
	// statement finished, silently defeating the serialization callers rely on.
	if _, ok := db.GetTx(ctx); !ok {
		return nil, fmt.Errorf("find email change request for update: %w", errNoTransaction)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", emailChangeRequestsTable)
	row, err := r.querier(spanCtx).FindEmailChangeRequestByTokenHashForUpdate(spanCtx, tokenHash.String())
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, emailchangerequest.ErrEmailChangeRequestNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find email change request for update: %w", mappedErr)
	}
	return emailChangeRequestFromRow(row)
}

func (r *emailChangeRequestRepository) Delete(ctx context.Context, id uuid.UUID) error {
	spanCtx, span := r.startDBSpan(ctx, "DELETE", emailChangeRequestsTable)
	err := r.querier(spanCtx).DeleteEmailChangeRequest(spanCtx, toPgUUID(id))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete email change request: %w", err)
	}
	return nil
}
