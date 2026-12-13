package ssolinkrequest

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/ssolinkrequest Repository

import (
	"context"

	"github.com/google/uuid"
)

// Repository stores link requests keyed by the hash of their token (ADR-033).
// Implementations never receive or persist the plaintext token.
type Repository interface {
	// ReplaceForUser stores r in place of the user's existing request, if
	// any, because storage keeps at most one request per account (SPEC-012).
	// Replacing an existing request must not lock the users row: the link
	// confirmation locks the users row before the request row, so waiting for
	// the users row while holding the request row would deadlock.
	ReplaceForUser(ctx context.Context, r SSOLinkRequest) error
	// FindByTokenHash looks up the request without a row lock. The link flow
	// uses it before BEGIN to learn the user ID, because the users row must be
	// locked before the request row to avoid deadlocks (SPEC-012). It returns
	// the request even if expired, and ErrSSOLinkRequestNotFound only when no
	// row matches.
	FindByTokenHash(ctx context.Context, tokenHash TokenHash) (SSOLinkRequest, error)
	// FindByTokenHashForUpdate locks the matching row (SELECT ... FOR UPDATE)
	// so concurrent link confirmations serialize; it must be called inside a
	// transaction after locking the users row. It returns the request even if
	// expired, and ErrSSOLinkRequestNotFound only when no row matches.
	FindByTokenHashForUpdate(ctx context.Context, tokenHash TokenHash) (SSOLinkRequest, error)
	// DeleteByTokenHash succeeds even when no row matches, so cancelling is
	// idempotent (SPEC-012).
	DeleteByTokenHash(ctx context.Context, tokenHash TokenHash) error
	// DeleteByUserID deletes the user's pending request, if any, when the
	// account's email changes (SPEC-014). Call it in the transaction that
	// changes the email, after locking the users row; it fails outside a
	// transaction.
	DeleteByUserID(ctx context.Context, userID uuid.UUID) error
}
