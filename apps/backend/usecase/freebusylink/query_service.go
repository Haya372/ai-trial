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
