package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const userIdentitiesTable = "user_identities"

// alreadyLinkedConstraints are the domain invariants of UserIdentity. Other
// unique violations (a primary key collision) are bugs, not a linked
// identity, so they are not reported as ErrIdentityAlreadyLinked.
var alreadyLinkedConstraints = map[string]struct{}{
	"idx_user_identities_provider_subject": {},
	"idx_user_identities_user_id_provider": {},
}

type userIdentityRepository struct {
	baseRepository
}

func NewUserIdentityRepository(pool *pgxpool.Pool, tp trace.TracerProvider) useridentity.Repository {
	return &userIdentityRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func userIdentityFromRow(row query.UserIdentity) useridentity.UserIdentity {
	return useridentity.Restore(useridentity.RestoreParams{
		ID:        uuid.UUID(row.ID.Bytes),
		UserID:    uuid.UUID(row.UserID.Bytes),
		Provider:  row.Provider,
		Subject:   row.Subject,
		CreatedAt: row.CreatedAt.Time,
	})
}

func isAlreadyLinkedViolation(err error) bool {
	constraint, ok := uniqueViolationConstraint(err)
	if !ok {
		return false
	}
	_, ok = alreadyLinkedConstraints[constraint]
	return ok
}

func (r *userIdentityRepository) Create(ctx context.Context, i useridentity.UserIdentity) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("create user identity: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", userIdentitiesTable)
	err = q.InsertUserIdentity(spanCtx, query.InsertUserIdentityParams{
		ID:        toPgUUID(i.ID()),
		UserID:    toPgUUID(i.UserID()),
		Provider:  i.Provider(),
		Subject:   i.Subject(),
		CreatedAt: toPgTimestamptz(i.CreatedAt(), true),
	})
	endDBSpan(span, err)
	if err != nil {
		if isAlreadyLinkedViolation(err) {
			return useridentity.ErrIdentityAlreadyLinked
		}
		return fmt.Errorf("create user identity: %w", err)
	}
	return nil
}

func (r *userIdentityRepository) FindByProviderSubject(
	ctx context.Context, provider, subject string,
) (useridentity.UserIdentity, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", userIdentitiesTable)
	params := query.FindUserIdentityByProviderSubjectParams{Provider: provider, Subject: subject}
	row, err := r.querier(spanCtx).FindUserIdentityByProviderSubject(spanCtx, params)
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, useridentity.ErrUserIdentityNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find user identity by provider and subject: %w", mappedErr)
	}
	return userIdentityFromRow(row), nil
}

func (r *userIdentityRepository) FindByUserIDAndProvider(
	ctx context.Context, userID uuid.UUID, provider string,
) (useridentity.UserIdentity, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", userIdentitiesTable)
	params := query.FindUserIdentityByUserIDAndProviderParams{UserID: toPgUUID(userID), Provider: provider}
	row, err := r.querier(spanCtx).FindUserIdentityByUserIDAndProvider(spanCtx, params)
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, useridentity.ErrUserIdentityNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find user identity by user and provider: %w", mappedErr)
	}
	return userIdentityFromRow(row), nil
}

func (r *userIdentityRepository) DeleteByUserIDAndProvider(
	ctx context.Context, userID uuid.UUID, provider string,
) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete user identity by user and provider: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", userIdentitiesTable)
	params := query.DeleteUserIdentityByUserIDAndProviderParams{UserID: toPgUUID(userID), Provider: provider}
	err = q.DeleteUserIdentityByUserIDAndProvider(spanCtx, params)
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete user identity by user and provider: %w", err)
	}
	return nil
}
