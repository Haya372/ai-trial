// Package seriesexclusion decides what becomes of a series when one of its
// occurrences is removed from it.
package seriesexclusion

import (
	"context"
	"fmt"
	"time"

	rs "github.com/Haya372/ai-trial/backend/domain/recurringeventseries"
)

// Decision is either Excluded, the series to store, or DeleteSeries.
type Decision struct {
	Excluded     rs.RecurringEventSeries
	DeleteSeries bool
}

type Decider struct {
	seriesRepo rs.Repository
}

func NewDecider(seriesRepo rs.Repository) *Decider {
	return &Decider{seriesRepo: seriesRepo}
}

// Decide excludes the date of the occurrence starting at start from the
// series, so that it is not produced again, or decides to delete the series
// when no occurrence is left. The caller must have removed that occurrence
// from the series already, or it would be counted.
func (d *Decider) Decide(ctx context.Context, series rs.RecurringEventSeries, start time.Time) (Decision, error) {
	excluded, err := series.ExcludeOccurrence(start)
	if err != nil {
		return Decision{}, fmt.Errorf("exclude occurrence: %w", err)
	}
	n, err := d.seriesRepo.CountOccurrences(ctx, series.ID())
	if err != nil {
		return Decision{}, fmt.Errorf("count occurrences: %w", err)
	}
	if n == 0 {
		return Decision{DeleteSeries: true}, nil
	}
	return Decision{Excluded: excluded}, nil
}
