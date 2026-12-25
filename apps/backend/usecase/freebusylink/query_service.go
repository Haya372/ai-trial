package freebusylink

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
)

// BusyQueryService is a read-only interface rather than a method on a write
// repository because fetching busy times is a Query (ADR-022). It returns
// bare intervals so no title, place or other detail of an event enters the
// domain or use case layers (SPEC-015, PRD-015 non-functional requirements).
type BusyQueryService interface {
	// ListBusyIntervals returns the start and end of every event on userID's
	// calendar, the same ones GET /events shows (own events, recurrence
	// occurrences and subscribed events), that overlaps [from, to), ordered
	// by start.
	ListBusyIntervals(ctx context.Context, userID uuid.UUID, from, to time.Time) ([]freebusylink.Interval, error)
}

type LinkQueryService interface {
	// ListActiveByUser returns the user's links with ExpiresAt after now,
	// newest first. now is the use case's own clock, not the DB's NOW(), so
	// the list and viewing agree on what has expired (SPEC-015).
	ListActiveByUser(ctx context.Context, userID uuid.UUID, now time.Time) ([]LinkReadModel, error)
}

// ViewLinkReadModel carries the link as an entity so the viewing use case
// can apply its expiry and window rules, plus the publisher's display name
// that the link aggregate doesn't hold.
type ViewLinkReadModel struct {
	Link                 freebusylink.FreeBusyLink
	PublisherDisplayName string
}

type ViewLinkQueryService interface {
	// FindViewByTokenHash returns the link even if it has expired, so the
	// caller can tell an expired link (410) from a missing one (404). It
	// returns freebusylink.ErrFreeBusyLinkNotFound when no link matches,
	// which also covers a deleted publisher since deleting a user cascades
	// to their links.
	FindViewByTokenHash(ctx context.Context, hash freebusylink.TokenHash) (ViewLinkReadModel, error)
}
