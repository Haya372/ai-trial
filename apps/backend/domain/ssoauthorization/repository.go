package ssoauthorization

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/ssoauthorization Repository

import "context"

// Repository stores authorization requests keyed by the hash of their state
// (ADR-033). Implementations never receive or persist the plaintext state.
type Repository interface {
	Create(ctx context.Context, a SSOAuthorization) error
	// FindByStateHashForUpdate locks the matching row (SELECT ... FOR UPDATE)
	// so concurrent callbacks with the same state serialize and only the first
	// one can use it (SPEC-012). It must be called inside a transaction
	// (ADR-024). It returns the request even if expired so callers can decide
	// via Verify, and ErrSSOAuthorizationNotFound only when no row matches.
	FindByStateHashForUpdate(ctx context.Context, stateHash StateHash) (SSOAuthorization, error)
	// Delete removes the request once used. Call it in the same transaction
	// as FindByStateHashForUpdate.
	Delete(ctx context.Context, stateHash StateHash) error
}
