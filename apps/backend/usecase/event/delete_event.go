package event

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	domainevent "github.com/Haya372/ai-trial/backend/domain/event"
	rs "github.com/Haya372/ai-trial/backend/domain/recurringeventseries"
	"github.com/Haya372/ai-trial/backend/domain/service/occurrencetarget"
	"github.com/Haya372/ai-trial/backend/domain/service/seriesexclusion"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type DeleteEventInput struct {
	ID uuid.UUID
	// Scope is nil when omitted. The command validates the value.
	Scope *string
}

type DeleteEventCommand struct {
	repo       domainevent.Repository
	seriesRepo rs.Repository
	target     *occurrencetarget.Locker
	exclusion  *seriesexclusion.Decider
	txManager  usecase.TransactionManager
}

func NewDeleteEventCommand(
	r domainevent.Repository,
	sr rs.Repository,
	target *occurrencetarget.Locker,
	exclusion *seriesexclusion.Decider,
	tx usecase.TransactionManager,
) *DeleteEventCommand {
	return &DeleteEventCommand{repo: r, seriesRepo: sr, target: target, exclusion: exclusion, txManager: tx}
}

func (c *DeleteEventCommand) Execute(ctx context.Context, userID uuid.UUID, in DeleteEventInput) error {
	if err := validateScope(in.Scope); err != nil {
		return err
	}

	return c.txManager.RunInTx(ctx, func(ctx context.Context) error {
		existing, series, err := c.target.Lock(ctx, in.ID, userID)
		if err != nil {
			return err
		}
		if series == nil {
			return c.deleteOneOff(ctx, scopeOf(in.Scope), existing)
		}
		return c.deleteOccurrence(ctx, scopeOf(in.Scope), existing, series)
	})
}

func (c *DeleteEventCommand) deleteOneOff(ctx context.Context, scope string, existing domainevent.Event) error {
	if err := checkOneOffScope(scope); err != nil {
		return err
	}
	if err := c.repo.Delete(ctx, existing.ID()); err != nil {
		return fmt.Errorf("delete event: %w", err)
	}
	return nil
}

func (c *DeleteEventCommand) deleteOccurrence(
	ctx context.Context, scope string, existing domainevent.Event, series rs.RecurringEventSeries,
) error {
	switch scope {
	case scopeSingle:
		if err := c.repo.Delete(ctx, existing.ID()); err != nil {
			return fmt.Errorf("delete event: %w", err)
		}
		return c.excludeOccurrence(ctx, series, existing.StartAt())
	case scopeFuture:
		return c.deleteFollowing(ctx, existing, series)
	case scopeAll:
		if err := c.seriesRepo.Delete(ctx, series.ID()); err != nil {
			return fmt.Errorf("delete series: %w", err)
		}
		return nil
	default:
		return scopeRequired()
	}
}

// deleteFollowing deletes the target and the occurrences after it. On the
// first occurrence none is left, so the series goes too and the result is the
// same as "all", without reading the occurrences to tell which one is first.
func (c *DeleteEventCommand) deleteFollowing(
	ctx context.Context, existing domainevent.Event, series rs.RecurringEventSeries,
) error {
	ended, _ := series.EndBefore(existing.StartAt())
	if err := c.seriesRepo.Update(ctx, ended); err != nil {
		return fmt.Errorf("end series: %w", err)
	}
	if err := c.seriesRepo.DeleteOccurrencesFrom(ctx, series.ID(), existing.StartAt()); err != nil {
		return fmt.Errorf("delete following occurrences: %w", err)
	}
	n, err := c.seriesRepo.CountOccurrences(ctx, series.ID())
	if err != nil {
		return fmt.Errorf("count occurrences: %w", err)
	}
	if n > 0 {
		return nil
	}
	if err := c.seriesRepo.Delete(ctx, series.ID()); err != nil {
		return fmt.Errorf("delete empty series: %w", err)
	}
	return nil
}

// excludeOccurrence stores the series without the deleted occurrence's date,
// or deletes the series when no occurrence is left.
func (c *DeleteEventCommand) excludeOccurrence(
	ctx context.Context, series rs.RecurringEventSeries, start time.Time,
) error {
	d, err := c.exclusion.Decide(ctx, series, start)
	if err != nil {
		return err
	}
	if d.DeleteSeries {
		if err := c.seriesRepo.Delete(ctx, series.ID()); err != nil {
			return fmt.Errorf("delete empty series: %w", err)
		}
		return nil
	}
	if err := c.seriesRepo.Update(ctx, d.Excluded); err != nil {
		return fmt.Errorf("update series: %w", err)
	}
	return nil
}
