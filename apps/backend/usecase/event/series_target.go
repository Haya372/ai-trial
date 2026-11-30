package event

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	domainevent "github.com/Haya372/ai-trial/backend/domain/event"
	rs "github.com/Haya372/ai-trial/backend/domain/recurringeventseries"
	"github.com/Haya372/ai-trial/backend/domain/service/ownedevent"
)

// errSeriesMissing is not a DomainError: an event row refers to its series
// through a foreign key, so it comes from inconsistent data, not user input.
var errSeriesMissing = errors.New("event refers to a series that does not exist")

// lockTarget locks the series row before the event row. "future" and "all"
// lock the series and then its occurrences, so taking the event first could
// deadlock against them. An unlocked read tells which series to lock.
// The series is nil for a one-off event.
func lockTarget(
	ctx context.Context,
	repo domainevent.Repository,
	seriesRepo rs.Repository,
	logger *slog.Logger,
	id, userID uuid.UUID,
) (domainevent.Event, rs.RecurringEventSeries, error) {
	ev, err := ownedevent.NewFinder(repo, logger).Find(ctx, id, userID)
	if err != nil {
		return nil, nil, err
	}
	var series rs.RecurringEventSeries
	if seriesID, ok := ev.SeriesID(); ok {
		// A missing series is decided by the locked read below: a concurrent
		// "single" deletes an emptied series but keeps the detached event.
		if series, err = lockSeries(ctx, seriesRepo, seriesID); err != nil {
			return nil, nil, err
		}
	}
	ev, err = ownedevent.NewFinder(repo, logger).FindForUpdate(ctx, id, userID)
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
		if series, err = lockSeries(ctx, seriesRepo, seriesID); err != nil {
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
func lockSeries(ctx context.Context, seriesRepo rs.Repository, id uuid.UUID) (rs.RecurringEventSeries, error) {
	series, err := seriesRepo.FindByIDForUpdate(ctx, id)
	if errors.Is(err, rs.ErrRecurringSeriesNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock series: %w", err)
	}
	return series, nil
}

// endSeriesBefore ends the series the day before the occurrence starting at
// start and deletes the occurrences from it on. A change moves the target out
// of the series first so that it survives; a delete leaves it to be deleted.
func endSeriesBefore(
	ctx context.Context, seriesRepo rs.Repository, series rs.RecurringEventSeries, start time.Time,
) error {
	ended, _ := series.EndBefore(start)
	if err := seriesRepo.Update(ctx, ended); err != nil {
		return fmt.Errorf("end series: %w", err)
	}
	if err := seriesRepo.DeleteOccurrencesFrom(ctx, series.ID(), start); err != nil {
		return fmt.Errorf("delete following occurrences: %w", err)
	}
	return nil
}

// excludeOrDeleteSeries excludes the date of the occurrence starting at start
// from the series, after the caller removed that occurrence from it, and
// deletes the series instead when no occurrence is left.
func excludeOrDeleteSeries(
	ctx context.Context, seriesRepo rs.Repository, series rs.RecurringEventSeries, start time.Time,
) error {
	excluded, err := series.ExcludeOccurrence(start)
	if err != nil {
		return fmt.Errorf("exclude occurrence: %w", err)
	}
	n, err := seriesRepo.CountOccurrences(ctx, series.ID())
	if err != nil {
		return fmt.Errorf("count occurrences: %w", err)
	}
	if n == 0 {
		if err := seriesRepo.Delete(ctx, series.ID()); err != nil {
			return fmt.Errorf("delete empty series: %w", err)
		}
		return nil
	}
	if err := seriesRepo.Update(ctx, excluded); err != nil {
		return fmt.Errorf("update series: %w", err)
	}
	return nil
}
