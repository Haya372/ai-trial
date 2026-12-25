package freebusylink

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/freebusylink Repository

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Repository interface {
	// Create saves an issued link. Call it inside a transaction (ADR-024,
	// ADR-047).
	Create(ctx context.Context, l FreeBusyLink) (FreeBusyLink, error)
	// ListActiveByUser returns the user's links with ExpiresAt after now,
	// newest first. now is the use case's own clock, not the DB's NOW(), so
	// the list and viewing agree on what has expired (SPEC-015).
	ListActiveByUser(ctx context.Context, userID uuid.UUID, now time.Time) ([]FreeBusyLink, error)
	// DeleteByUser deletes the link only if userID issued it, and returns
	// ErrFreeBusyLinkNotFound otherwise, so another user's link looks like
	// a missing one. Call it inside a transaction (ADR-024, ADR-047).
	DeleteByUser(ctx context.Context, id, userID uuid.UUID) error
	// FindByTokenHash returns the link even if it has expired, so the caller
	// can tell an expired link (410) from a missing one (404) with
	// IsExpired. It returns ErrFreeBusyLinkNotFound when no link matches.
	FindByTokenHash(ctx context.Context, hash TokenHash) (FreeBusyLink, error)
}
