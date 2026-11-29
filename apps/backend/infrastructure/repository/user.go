package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const usersTable = "users"

// errUserLockColumnsNotImplemented marks repository methods that need the
// users.failed_login_count and users.locked_until columns, which #491 adds.
var errUserLockColumnsNotImplemented = errors.New("user lock columns are not implemented yet (#491)")

type userRepository struct {
	baseRepository
}

func NewUserRepository(pool *pgxpool.Pool, tp trace.TracerProvider) user.Repository {
	return &userRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *userRepository) Create(
	ctx context.Context, email user.Email, displayName string, password user.Password,
) (user.User, error) {
	spanCtx, span := r.startDBSpan(ctx, "INSERT", usersTable)
	row, err := r.querier(spanCtx).InsertUser(spanCtx, query.InsertUserParams{
		Email:        string(email),
		DisplayName:  displayName,
		PasswordHash: password.Hash(),
	})
	endDBSpan(span, err)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, user.ErrEmailTaken
		}
		return nil, err
	}
	return user.New(uuid.UUID(row.ID.Bytes), email, row.DisplayName, password.Hash()), nil
}

func (r *userRepository) FindByEmail(ctx context.Context, email user.Email) (user.User, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", usersTable)
	row, err := r.querier(spanCtx).FindUserByEmail(spanCtx, string(email))
	endDBSpanNotFound(span, err)
	if notFound, _, err := checkNotFound(err, user.ErrUserNotFound); notFound {
		return nil, err
	}
	return user.New(uuid.UUID(row.ID.Bytes), email, row.DisplayName, row.PasswordHash), nil
}

func (r *userRepository) FindByID(ctx context.Context, id uuid.UUID) (user.User, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", usersTable)
	row, err := r.querier(spanCtx).FindUserByID(spanCtx, toPgUUID(id))
	endDBSpanNotFound(span, err)
	if notFound, _, err := checkNotFound(err, user.ErrUserNotFound); notFound {
		return nil, err
	}
	email, err := user.NewEmail(row.Email)
	if err != nil {
		return nil, err
	}
	return user.New(uuid.UUID(row.ID.Bytes), email, row.DisplayName, row.PasswordHash), nil
}

func (r *userRepository) FindByIDForUpdate(_ context.Context, _ uuid.UUID) (user.User, error) {
	return nil, errUserLockColumnsNotImplemented
}

func (r *userRepository) Update(_ context.Context, _ user.User) error {
	return errUserLockColumnsNotImplemented
}
