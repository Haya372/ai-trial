package freebusylink

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
)

// BusyQueryService is read-only so viewing a link depends on neither the
// event nor the link write model (ADR-022). It returns bare intervals so no
// title, place or other detail of an event reaches the free/busy view
// (SPEC-015).
type BusyQueryService interface {
	// ListBusyIntervals returns the events on userID's calendar, the same
	// ones GET /events shows (own events, recurrence occurrences and
	// subscribed events), that overlap [from, to), ordered by start.
	ListBusyIntervals(ctx context.Context, userID uuid.UUID, from, to time.Time) ([]freebusylink.Interval, error)
}
