// Package occurrencetarget locks an event, and its series when it is an
// occurrence, before a change or a delete.
package occurrencetarget

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/event"
	rs "github.com/Haya372/ai-trial/backend/domain/recurringeventseries"
	"github.com/Haya372/ai-trial/backend/domain/service/ownedevent"
)

// errSeriesMissing is not a DomainError: an event row refers to its series
// through a foreign key, so it comes from inconsistent data, not user input.
var errSeriesMissing = errors.New("event refers to a series that does not exist")

type Locker struct {
	ownedEvent *ownedevent.Finder
	seriesRepo rs.Repository
}

func NewLocker(ownedEvent *ownedevent.Finder, seriesRepo rs.Repository) *Locker {
	return &Locker{ownedEvent: ownedEvent, seriesRepo: seriesRepo}
}

// Lock locks the series row before the event row. "future" and "all" lock
// the series and then its occurrences, so taking the event first could
// deadlock against them. An unlocked read tells which series to lock.
// The series is nil for a one-off event.
func (l *Locker) Lock(ctx context.Context, id, userID uuid.UUID) (event.Event, rs.RecurringEventSeries, error) {
	ev, err := l.ownedEvent.Find(ctx, id, userID)
	if err != nil {
		return nil, nil, err
	}
	var series rs.RecurringEventSeries
	if seriesID, ok := ev.SeriesID(); ok {
		// A missing series is decided by the locked read below: a concurrent
		// "single" deletes an emptied series but keeps the detached event.
		if series, err = l.lockSeries(ctx, seriesID); err != nil {
			return nil, nil, err
		}
	}
	ev, err = l.ownedEvent.FindForUpdate(ctx, id, userID)
	if err != nil {
		return nil, nil, err
	}
	// The series may have changed before the event was locked: detached by
	// another request, or converted from a one-off. Locking the new series
	// after the event breaks the order, but only in that rare race.
	seriesID, ok := ev.SeriesID()
	if !ok {
		return ev, nil, nil
	}
	if series == nil || series.ID() != seriesID {
		if series, err = l.lockSeries(ctx, seriesID); err != nil {
			return nil, nil, err
		}
	}
	if series == nil {
		// The locked event still refers to the series, so the foreign key
		// keeps the series alive; reaching here means inconsistent data.
		return nil, nil, fmt.Errorf("%w: event %s, series %s", errSeriesMissing, id, seriesID)
	}
	return ev, series, nil
}

// lockSeries returns nil, without an error, for a series that no longer exists.
func (l *Locker) lockSeries(ctx context.Context, id uuid.UUID) (rs.RecurringEventSeries, error) {
	series, err := l.seriesRepo.FindByIDForUpdate(ctx, id)
	if errors.Is(err, rs.ErrRecurringSeriesNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock series: %w", err)
	}
	return series, nil
}
