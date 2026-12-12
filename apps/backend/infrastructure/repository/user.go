package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

const usersTable = "users"

type userRepository struct {
	baseRepository
}

func NewUserRepository(pool *pgxpool.Pool, tp trace.TracerProvider) user.Repository {
	return &userRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *userRepository) Create(
	ctx context.Context, email user.Email, displayName string, password user.Password,
) (user.User, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", usersTable)
	row, err := q.InsertUser(spanCtx, query.InsertUserParams{
		Email:        string(email),
		DisplayName:  displayName,
		PasswordHash: toPgPasswordHash(password.Hash()),
	})
	endDBSpan(span, err)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, user.ErrEmailTaken
		}
		return nil, err
	}
	return user.New(uuid.UUID(row.ID.Bytes), email, row.DisplayName, password), nil
}

func (r *userRepository) FindByEmail(ctx context.Context, email user.Email) (user.User, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", usersTable)
	row, err := r.querier(spanCtx).FindUserByEmail(spanCtx, string(email))
	endDBSpanNotFound(span, err)
	if notFound, _, err := checkNotFound(err, user.ErrUserNotFound); notFound {
		return nil, err
	}
	// The generated row types are identical structs, one per query.
	return userFromRow(query.FindUserByIDRow(row))
}

func (r *userRepository) FindAllByEmailIgnoringCase(ctx context.Context, email user.Email) ([]user.User, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", usersTable)
	rows, err := r.querier(spanCtx).FindUsersByLowerEmail(spanCtx, string(email))
	endDBSpan(span, err)
	if err != nil {
		return nil, fmt.Errorf("find users by email ignoring case: %w", err)
	}
	users := make([]user.User, 0, len(rows))
	for _, row := range rows {
		u, err := userFromRow(query.FindUserByIDRow(row))
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, nil
}

func (r *userRepository) FindByID(ctx context.Context, id uuid.UUID) (user.User, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", usersTable)
	row, err := r.querier(spanCtx).FindUserByID(spanCtx, toPgUUID(id))
	endDBSpanNotFound(span, err)
	if notFound, _, err := checkNotFound(err, user.ErrUserNotFound); notFound {
		return nil, err
	}
	return userFromRow(row)
}

func (r *userRepository) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (user.User, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("find user for update: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", usersTable)
	row, err := q.FindUserByIDForUpdate(spanCtx, toPgUUID(id))
	endDBSpanNotFound(span, err)
	if notFound, wasNoRows, mappedErr := checkNotFound(err, user.ErrUserNotFound); notFound {
		if wasNoRows {
			return nil, mappedErr
		}
		return nil, fmt.Errorf("find user for update: %w", mappedErr)
	}
	return userFromRow(query.FindUserByIDRow(row))
}

func (r *userRepository) CreateWithoutPassword(
	ctx context.Context, email user.Email, displayName string,
) (user.User, error) {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return nil, fmt.Errorf("create user without password: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "INSERT", usersTable)
	row, err := q.InsertUserWithoutPassword(spanCtx, query.InsertUserWithoutPasswordParams{
		Email:       string(email),
		DisplayName: displayName,
	})
	endDBSpan(span, err)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, user.ErrEmailTaken
		}
		return nil, err
	}
	return user.NewWithoutPassword(uuid.UUID(row.ID.Bytes), email, row.DisplayName), nil
}

func (r *userRepository) LockEmailIgnoringCase(ctx context.Context, email user.Email) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("lock email: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "SELECT", usersTable)
	err = q.LockUserEmail(spanCtx, string(email))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("lock email: %w", err)
	}
	return nil
}

func (r *userRepository) Update(ctx context.Context, u user.User) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	lockedUntil := u.LockedUntil()
	spanCtx, span := r.startDBSpan(ctx, "UPDATE", usersTable)
	rows, err := q.UpdateUser(spanCtx, query.UpdateUserParams{
		ID:           toPgUUID(u.ID()),
		Email:        string(u.Email()),
		PasswordHash: toPgPasswordHash(u.PasswordHash()),
		//nolint:gosec // the domain keeps the count within 0..4
		FailedLoginCount: int32(u.FailedLoginCount()),
		LockedUntil:      toPgTimestamptz(derefTime(lockedUntil), lockedUntil != nil),
	})
	endDBSpan(span, err)
	if err != nil {
		if isUniqueViolation(err) {
			return user.ErrEmailTaken
		}
		return fmt.Errorf("update user: %w", err)
	}
	// The user may have been deleted after the caller read it.
	if rows == 0 {
		return user.ErrUserNotFound
	}
	return nil
}

func (r *userRepository) Delete(ctx context.Context, id uuid.UUID) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	spanCtx, span := r.startDBSpan(ctx, "DELETE", usersTable)
	rows, err := q.DeleteUser(spanCtx, toPgUUID(id))
	endDBSpan(span, err)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	if rows == 0 {
		return user.ErrUserNotFound
	}
	return nil
}

var errInvalidStoredUserEmail = errors.New("restore user: stored email is not a valid email")

func userFromRow(row query.FindUserByIDRow) (user.User, error) {
	email, err := user.NewEmail(row.Email)
	if err != nil {
		// Not wrapped: the cause is a DomainError whose code, INVALID_FORMAT,
		// is shared with client-input errors, so a handler mapping that code
		// would answer this server-side fault as a 400.
		return nil, fmt.Errorf("%w (user %s)", errInvalidStoredUserEmail, uuid.UUID(row.ID.Bytes))
	}
	return user.Restore(user.RestoreParams{
		ID:               uuid.UUID(row.ID.Bytes),
		Email:            email,
		DisplayName:      row.DisplayName,
		PasswordHash:     row.PasswordHash.String,
		FailedLoginCount: int(row.FailedLoginCount),
		LockedUntil:      fromPgTimestamptz(row.LockedUntil),
	})
}

// toPgPasswordHash stores a passwordless account as NULL, never as an empty
// string, which the users_password_hash_not_empty check rejects (SPEC-012).
func toPgPasswordHash(hash string) pgtype.Text {
	return pgtype.Text{String: hash, Valid: hash != ""}
}

func derefTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}
