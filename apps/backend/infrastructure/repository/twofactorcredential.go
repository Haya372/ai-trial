package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const (
	twoFactorTable         = "user_totp_credentials"
	userRecoveryCodesTable = "user_recovery_codes"
)

type twoFactorCredentialRepository struct {
	baseRepository
}

func NewTwoFactorCredentialRepository(pool *pgxpool.Pool, tp trace.TracerProvider) twofactorcredential.Repository {
	return &twoFactorCredentialRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *twoFactorCredentialRepository) FindByUserID(
	ctx context.Context,
	userID uuid.UUID,
) (twofactorcredential.TwoFactorCredential, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", twoFactorTable)
	rows, err := r.querier(spanCtx).FindTwoFactorCredentialByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return nil, fmt.Errorf("find two-factor credential: %w", err)
	}
	return credentialFromRows(rows)
}

func (r *twoFactorCredentialRepository) FindByUserIDForUpdate(
	ctx context.Context,
	userID uuid.UUID,
) (twofactorcredential.TwoFactorCredential, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("find two-factor credential for update: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", twoFactorTable)
	cred, err := q.FindTwoFactorCredentialByUserIDForUpdate(spanCtx, toPgUUID(userID))
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, twofactorcredential.ErrTwoFactorNotEnabled); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find two-factor credential for update: %w", mappedErr)
	}
	// Read after the lock is held, in a statement of its own, so the codes are
	// the ones the previous lock holder committed.
	spanCtx, span = r.startDBSpan(ctx, "SELECT", userRecoveryCodesTable)
	codeRows, err := q.ListRecoveryCodesByUserID(spanCtx, cred.UserID)
	endDBSpan(span, err)
	if err != nil {
		return nil, fmt.Errorf("list recovery codes: %w", err)
	}
	return credentialFromRows(joinedRows(cred, codeRows))
}

// joinedRows shapes the locked credential and its codes like the rows of
// FindTwoFactorCredentialByUserID, so both reads share credentialFromRows.
func joinedRows(
	cred query.UserTotpCredential,
	codeRows []query.ListRecoveryCodesByUserIDRow,
) []query.FindTwoFactorCredentialByUserIDRow {
	base := query.FindTwoFactorCredentialByUserIDRow{
		UserID:           cred.UserID,
		EncryptedSecret:  cred.EncryptedSecret,
		KeyVersion:       cred.KeyVersion,
		LastUsedTimeStep: cred.LastUsedTimeStep,
		EnabledAt:        cred.EnabledAt,
		CreatedAt:        cred.CreatedAt,
	}
	if len(codeRows) == 0 {
		return []query.FindTwoFactorCredentialByUserIDRow{base}
	}
	rows := make([]query.FindTwoFactorCredentialByUserIDRow, len(codeRows))
	for i, cr := range codeRows {
		row := base
		row.CodeHash = pgtype.Text{String: cr.CodeHash, Valid: true}
		row.CodeKeyVersion = pgtype.Int2{Int16: cr.KeyVersion, Valid: true}
		row.CodeCreatedAt = cr.CreatedAt
		rows[i] = row
	}
	return rows
}

func (r *twoFactorCredentialRepository) Create(ctx context.Context, c twofactorcredential.TwoFactorCredential) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("create two-factor credential: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", twoFactorTable)
	err = q.InsertTwoFactorCredential(spanCtx, query.InsertTwoFactorCredentialParams{
		UserID:           toPgUUID(c.UserID()),
		EncryptedSecret:  c.EncryptedSecret().Bytes(),
		KeyVersion:       int16(c.KeyVersion()),
		LastUsedTimeStep: c.LastUsedTimeStep(),
		EnabledAt:        toPgTimestamptz(c.EnabledAt(), true),
		CreatedAt:        toPgTimestamptz(c.CreatedAt(), true),
	})
	if isUniqueViolation(err) {
		// The primary key user_id is the only unique constraint of the
		// table, so this is a second enabling for the same user.
		span.End()
		return twofactorcredential.ErrTwoFactorAlreadyEnabled
	}
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("create two-factor credential: %w", err)
	}
	return r.insertRecoveryCodes(ctx, c)
}

func (r *twoFactorCredentialRepository) UpdateVerification(
	ctx context.Context,
	c twofactorcredential.TwoFactorCredential,
) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("update two-factor verification: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "UPDATE", twoFactorTable)
	n, err := q.UpdateTwoFactorCredentialVerification(spanCtx, query.UpdateTwoFactorCredentialVerificationParams{
		UserID:           toPgUUID(c.UserID()),
		LastUsedTimeStep: c.LastUsedTimeStep(),
		EncryptedSecret:  c.EncryptedSecret().Bytes(),
		KeyVersion:       int16(c.KeyVersion()),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("update two-factor verification: %w", err)
	}
	if n == 0 {
		return twofactorcredential.ErrTwoFactorNotEnabled
	}
	return nil
}

func (r *twoFactorCredentialRepository) ReplaceRecoveryCodes(
	ctx context.Context,
	c twofactorcredential.TwoFactorCredential,
) error {
	if err := r.deleteRecoveryCodes(ctx, c.UserID()); err != nil {
		return fmt.Errorf("replace recovery codes: %w", err)
	}
	return r.insertRecoveryCodes(ctx, c)
}

func (r *twoFactorCredentialRepository) DeleteRecoveryCode(
	ctx context.Context,
	userID uuid.UUID,
	code twofactorcredential.RecoveryCode,
) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete recovery code: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", userRecoveryCodesTable)
	n, err := q.DeleteRecoveryCode(spanCtx, query.DeleteRecoveryCodeParams{
		UserID:   toPgUUID(userID),
		CodeHash: code.Hash().String(),
	})
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete recovery code: %w", err)
	}
	if n == 0 {
		// The code was used or replaced after it was read. Reporting a
		// mismatch keeps one recovery code from being accepted twice.
		return twofactorcredential.ErrRecoveryCodeMismatch
	}
	return nil
}

func (r *twoFactorCredentialRepository) CountRecoveryCodes(ctx context.Context, userID uuid.UUID) (int, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", userRecoveryCodesTable)
	n, err := r.querier(spanCtx).CountRecoveryCodesByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return 0, fmt.Errorf("count recovery codes: %w", err)
	}
	return int(n), nil
}

func (r *twoFactorCredentialRepository) DeleteByUserID(ctx context.Context, userID uuid.UUID) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete two-factor credential: %w", err)
	}
	if err := r.deleteRecoveryCodes(ctx, userID); err != nil {
		return fmt.Errorf("delete two-factor credential: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", twoFactorTable)
	err = q.DeleteTwoFactorCredentialByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete two-factor credential: %w", err)
	}
	return nil
}

func (r *twoFactorCredentialRepository) insertRecoveryCodes(
	ctx context.Context,
	c twofactorcredential.TwoFactorCredential,
) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("insert recovery codes: %w", err)
	}
	codes := c.RecoveryCodes()
	params := query.InsertRecoveryCodesParams{
		UserID:      toPgUUID(c.UserID()),
		CodeHashes:  make([]string, len(codes)),
		KeyVersions: make([]int16, len(codes)),
		CreatedAts:  make([]pgtype.Timestamptz, len(codes)),
	}
	for i, rc := range codes {
		params.CodeHashes[i] = rc.Hash().String()
		params.KeyVersions[i] = int16(rc.KeyVersion())
		params.CreatedAts[i] = toPgTimestamptz(rc.CreatedAt(), true)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", userRecoveryCodesTable)
	err = q.InsertRecoveryCodes(spanCtx, params)
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("insert recovery codes: %w", err)
	}
	return nil
}

func (r *twoFactorCredentialRepository) deleteRecoveryCodes(ctx context.Context, userID uuid.UUID) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete recovery codes: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", userRecoveryCodesTable)
	err = q.DeleteRecoveryCodesByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete recovery codes: %w", err)
	}
	return nil
}

// credentialFromRows rebuilds a credential from the joined rows: one per
// recovery code, or a single row with NULL code columns when none is left.
func credentialFromRows(
	rows []query.FindTwoFactorCredentialByUserIDRow,
) (twofactorcredential.TwoFactorCredential, error) {
	if len(rows) == 0 {
		return nil, twofactorcredential.ErrTwoFactorNotEnabled
	}
	row := rows[0]
	userID := uuid.UUID(row.UserID.Bytes)
	codes := make([]twofactorcredential.RecoveryCode, 0, len(rows))
	for _, cr := range rows {
		if !cr.CodeHash.Valid {
			continue
		}
		hash, err := twofactorcredential.NewCodeHash(cr.CodeHash.String)
		if err != nil {
			return nil, fmt.Errorf("restore recovery code (user %s): %w", userID, err)
		}
		// Converted without totp.NewKeyVersion because Restore validates it.
		codes = append(codes, twofactorcredential.NewRecoveryCode(
			hash,
			totp.KeyVersion(cr.CodeKeyVersion.Int16),
			cr.CodeCreatedAt.Time,
		))
	}
	enc, err := totp.NewEncryptedSecret(row.EncryptedSecret)
	if err != nil {
		return nil, fmt.Errorf("restore encrypted secret (user %s): %w", userID, err)
	}
	return twofactorcredential.Restore(twofactorcredential.RestoreParams{
		UserID:           userID,
		EncryptedSecret:  enc,
		KeyVersion:       totp.KeyVersion(row.KeyVersion),
		LastUsedTimeStep: row.LastUsedTimeStep,
		EnabledAt:        row.EnabledAt.Time,
		CreatedAt:        row.CreatedAt.Time,
		RecoveryCodes:    codes,
	})
}
