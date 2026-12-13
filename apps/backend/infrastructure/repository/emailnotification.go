package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	en "github.com/Haya372/ai-trial/backend/domain/emailnotification"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const emailNotificationsTable = "email_notifications"

// errClaimedRowMissing means SaveClaim matched no row although the caller's
// transaction should still hold the lock FindDueForUpdate took.
var errClaimedRowMissing = errors.New("claimed email notification not found")

var errInvalidStoredRecipient = errors.New("reconstruct recipient: stored address is not a valid email")

type emailNotificationRepository struct {
	baseRepository

	logger *slog.Logger
}

// NewEmailNotificationRepository returns an emailnotification.Repository
// backed by PostgreSQL. Log messages carry only the notification ID, never
// the recipient or template params (SPEC-010).
func NewEmailNotificationRepository(
	pool *pgxpool.Pool, logger *slog.Logger, tp trace.TracerProvider,
) en.Repository {
	return &emailNotificationRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}, logger}
}

func (r *emailNotificationRepository) Create(ctx context.Context, n en.EmailNotification) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("create email notification: %w", err)
	}
	params, err := encodeTemplateParams(n.TemplateParams())
	if err != nil {
		return fmt.Errorf("create email notification: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", emailNotificationsTable)
	err = q.InsertEmailNotification(spanCtx, query.InsertEmailNotificationParams{
		ID:             toPgUUID(n.ID()),
		UserID:         toPgUUID(n.UserID()),
		RecipientEmail: n.Recipient().String(),
		Kind:           string(n.Kind()),
		Status:         string(n.Status()),
		TemplateParams: params,
		AttemptCount:   int16(n.AttemptCount()), //nolint:gosec // bounded by MaxAttempts
		RequestedAt:    pgtype.Timestamptz{Time: n.RequestedAt(), Valid: true},
		NextAttemptAt:  toPgTimestamptz(n.NextAttemptAt()),
	})
	endDBSpan(span, err)
	if err != nil {
		r.logger.Error("insert email notification query failed", "notification_id", n.ID(), "error", err)
		return fmt.Errorf("create email notification: %w", err)
	}
	return nil
}

func (r *emailNotificationRepository) FindDueForUpdate(
	ctx context.Context, now time.Time,
) (en.EmailNotification, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("find due email notification: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", emailNotificationsTable)
	row, err := q.FindDueEmailNotificationForUpdate(spanCtx, pgtype.Timestamptz{Time: now, Valid: true})
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, err := checkNotFound(err, nil); notFound {
		if !wasNoRows {
			r.logger.Error("find due email notification query failed", "error", err)
			return nil, fmt.Errorf("find due email notification: %w", err)
		}
		return nil, nil
	}
	n, restoreErr := emailNotificationFromRow(row)
	if restoreErr != nil {
		// Log only the notification ID, never the recipient or params (SPEC-010).
		notifID := uuid.UUID(row.ID.Bytes)
		r.logger.Error("restore email notification failed", "notification_id", notifID, "error", restoreErr)
		return nil, &en.UnrestorableRecordError{
			ID:     notifID,
			UserID: uuid.UUID(row.UserID.Bytes),
			Kind:   row.Kind,
			Err:    restoreErr,
		}
	}
	return n, nil
}

func (r *emailNotificationRepository) SaveClaim(ctx context.Context, n en.EmailNotification) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("save email notification claim: %w", err)
	}
	params, err := encodeTemplateParams(n.TemplateParams())
	if err != nil {
		return fmt.Errorf("save email notification claim: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "UPDATE", emailNotificationsTable)
	updated, err := q.UpdateEmailNotificationClaim(spanCtx, query.UpdateEmailNotificationClaimParams{
		ID:              toPgUUID(n.ID()),
		Status:          string(n.Status()),
		AttemptCount:    int16(n.AttemptCount()), //nolint:gosec // bounded by MaxAttempts
		NextAttemptAt:   toPgTimestamptz(n.NextAttemptAt()),
		LastFailureCode: toPgFailureCode(n.LastFailureCode()),
		TemplateParams:  params,
	})
	endDBSpan(span, err)
	if err != nil {
		r.logger.Error("save email notification claim query failed", "notification_id", n.ID(), "error", err)
		return fmt.Errorf("save email notification claim: %w", err)
	}
	if updated == 0 {
		return fmt.Errorf("save email notification claim %s: %w", n.ID(), errClaimedRowMissing)
	}
	return nil
}

func (r *emailNotificationRepository) RecordResult(ctx context.Context, n en.EmailNotification) (bool, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return false, fmt.Errorf("record email notification result: %w", err)
	}
	params, err := encodeTemplateParams(n.TemplateParams())
	if err != nil {
		return false, fmt.Errorf("record email notification result: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "UPDATE", emailNotificationsTable)
	updated, err := q.UpdateEmailNotificationResult(spanCtx, query.UpdateEmailNotificationResultParams{
		ID:              toPgUUID(n.ID()),
		AttemptCount:    int16(n.AttemptCount()), //nolint:gosec // bounded by MaxAttempts
		Status:          string(n.Status()),
		NextAttemptAt:   toPgTimestamptz(n.NextAttemptAt()),
		SentAt:          toPgTimestamptz(n.SentAt()),
		LastFailureCode: toPgFailureCode(n.LastFailureCode()),
		TemplateParams:  params,
	})
	endDBSpan(span, err)
	if err != nil {
		r.logger.Error("record email notification result query failed", "notification_id", n.ID(), "error", err)
		return false, fmt.Errorf("record email notification result: %w", err)
	}
	return updated > 0, nil
}

func (r *emailNotificationRepository) MarkInvalidRecord(ctx context.Context, id uuid.UUID) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("mark email notification invalid_record: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "UPDATE", emailNotificationsTable)
	updated, err := q.MarkEmailNotificationInvalidRecord(spanCtx, toPgUUID(id))
	endDBSpan(span, err)
	if err != nil {
		r.logger.Error("mark email notification invalid_record query failed", "notification_id", id, "error", err)
		return fmt.Errorf("mark email notification invalid_record: %w", err)
	}
	if updated == 0 {
		return fmt.Errorf("mark email notification %s invalid_record: %w", id, errClaimedRowMissing)
	}
	return nil
}

func emailNotificationFromRow(row query.EmailNotification) (en.EmailNotification, error) {
	recipient, err := en.NewRecipientEmail(row.RecipientEmail)
	if err != nil {
		// Not wrapped: the cause is a DomainError whose code, INVALID_FORMAT,
		// is shared with client-input errors, so a handler mapping that code
		// would answer this server-side fault as a 400.
		return nil, errInvalidStoredRecipient
	}
	kind, err := en.NewEmailKind(row.Kind)
	if err != nil {
		return nil, fmt.Errorf("reconstruct kind: %w", err)
	}
	status, err := en.NewEmailStatus(row.Status)
	if err != nil {
		return nil, fmt.Errorf("reconstruct status: %w", err)
	}
	var lastFailureCode *en.FailureCode
	if row.LastFailureCode.Valid {
		code, err := en.NewFailureCode(row.LastFailureCode.String)
		if err != nil {
			return nil, fmt.Errorf("reconstruct failure code: %w", err)
		}
		lastFailureCode = &code
	}
	var values map[string]string
	if err := json.Unmarshal(row.TemplateParams, &values); err != nil {
		return nil, fmt.Errorf("reconstruct template params: %w", err)
	}
	return en.Restore(en.RestoreParams{
		ID:              uuid.UUID(row.ID.Bytes),
		UserID:          uuid.UUID(row.UserID.Bytes),
		Recipient:       recipient,
		Kind:            kind,
		Status:          status,
		AttemptCount:    int(row.AttemptCount),
		RequestedAt:     row.RequestedAt.Time,
		NextAttemptAt:   fromPgTimestamptz(row.NextAttemptAt),
		SentAt:          fromPgTimestamptz(row.SentAt),
		LastFailureCode: lastFailureCode,
		TemplateParams:  en.NewTemplateParams(values),
	})
}

func encodeTemplateParams(p en.TemplateParams) ([]byte, error) {
	b, err := json.Marshal(p.Values())
	if err != nil {
		return nil, fmt.Errorf("encode template params: %w", err)
	}
	return b, nil
}

func toPgTimestamptz(t time.Time, ok bool) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: ok}
}

func fromPgTimestamptz(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func toPgFailureCode(code en.FailureCode, ok bool) pgtype.Text {
	return pgtype.Text{String: string(code), Valid: ok}
}
