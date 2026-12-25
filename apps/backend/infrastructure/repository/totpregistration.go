package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const totpRegistrationsTable = "totp_registrations"

type totpRegistrationRepository struct {
	baseRepository
}

func NewTotpRegistrationRepository(pool *pgxpool.Pool, tp trace.TracerProvider) totpregistration.Repository {
	return &totpRegistrationRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *totpRegistrationRepository) FindByUserIDForUpdate(
	ctx context.Context,
	userID uuid.UUID,
) (totpregistration.TotpRegistration, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("find totp registration for update: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", totpRegistrationsTable)
	row, err := q.FindTotpRegistrationByUserIDForUpdate(spanCtx, toPgUUID(userID))
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, totpregistration.ErrTotpRegistrationNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find totp registration for update: %w", mappedErr)
	}
	return totpRegistrationFromRow(row)
}

func totpRegistrationFromRow(row query.TotpRegistration) (totpregistration.TotpRegistration, error) {
	userID := uuid.UUID(row.UserID.Bytes)
	enc, err := totp.NewEncryptedSecret(row.EncryptedSecret)
	if err != nil {
		return nil, fmt.Errorf("restore encrypted secret (user %s): %w", userID, err)
	}
	return totpregistration.Restore(totpregistration.RestoreParams{
		UserID:          userID,
		EncryptedSecret: enc,
		// Converted without totp.NewKeyVersion because Restore validates it.
		KeyVersion: totp.KeyVersion(row.KeyVersion),
		SessionID:  uuid.UUID(row.SessionID.Bytes),
		ExpiresAt:  row.ExpiresAt.Time,
		CreatedAt:  row.CreatedAt.Time,
	})
}

func (r *totpRegistrationRepository) Save(ctx context.Context, reg totpregistration.TotpRegistration) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("save totp registration: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", totpRegistrationsTable)
	err = q.UpsertTotpRegistration(spanCtx, query.UpsertTotpRegistrationParams{
		UserID:          toPgUUID(reg.UserID()),
		EncryptedSecret: reg.EncryptedSecret().Bytes(),
		KeyVersion:      int16(reg.KeyVersion()),
		SessionID:       toPgUUID(reg.SessionID()),
		ExpiresAt:       toPgTimestamptz(reg.ExpiresAt(), true),
		CreatedAt:       toPgTimestamptz(reg.CreatedAt(), true),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("save totp registration: %w", err)
	}
	return nil
}

func (r *totpRegistrationRepository) DeleteByUserID(ctx context.Context, userID uuid.UUID) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete totp registration: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", totpRegistrationsTable)
	err = q.DeleteTotpRegistrationByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete totp registration: %w", err)
	}
	return nil
}
