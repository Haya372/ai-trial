package event

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	domainevent "github.com/Haya372/ai-trial/backend/domain/event"
	rs "github.com/Haya372/ai-trial/backend/domain/recurringeventseries"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type DeleteEventInput struct {
	ID uuid.UUID
	// Scope is "" when omitted. The command validates the value.
	Scope string
}

type DeleteEventCommand struct {
	repo       domainevent.Repository
	seriesRepo rs.Repository
	txManager  usecase.TransactionManager
	logger     *slog.Logger
}

func NewDeleteEventCommand(
	r domainevent.Repository, sr rs.Repository, tx usecase.TransactionManager, logger *slog.Logger,
) *DeleteEventCommand {
	return &DeleteEventCommand{repo: r, seriesRepo: sr, txManager: tx, logger: logger}
}

func (c *DeleteEventCommand) Execute(ctx context.Context, userID uuid.UUID, in DeleteEventInput) error {
	switch in.Scope {
	case "", scopeSingle, scopeFuture, scopeAll:
	default:
		return validationDetail("scope", "INVALID_FORMAT", "scope must be single, future or all")
	}

	return c.txManager.RunInTx(ctx, func(ctx context.Context) error {
		existing, series, err := lockTarget(ctx, c.repo, c.seriesRepo, c.logger, in.ID, userID)
		if err != nil {
			return err
		}
		if series == nil {
			return c.deleteOneOff(ctx, in.Scope, existing)
		}
		return c.deleteOccurrence(ctx, in.Scope, existing, series)
	})
}

func (c *DeleteEventCommand) deleteOneOff(ctx context.Context, scope string, existing domainevent.Event) error {
	if scope == scopeFuture || scope == scopeAll {
		return validationDetail("scope", "NOT_IN_SERIES", "The event does not belong to a series")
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
		return excludeOrDeleteSeries(ctx, c.seriesRepo, series, existing.StartAt())
	case scopeFuture:
		return c.deleteFollowing(ctx, existing, series)
	case scopeAll:
		if err := c.seriesRepo.Delete(ctx, series.ID()); err != nil {
			return fmt.Errorf("delete series: %w", err)
		}
		return nil
	default:
		return validationDetail("scope", "REQUIRED", "scope is required for an occurrence of a series")
	}
}

// deleteFollowing deletes the target and the occurrences after it. On the
// first occurrence none is left, so the series goes too and the result is the
// same as "all", without reading the occurrences to tell which one is first.
func (c *DeleteEventCommand) deleteFollowing(
	ctx context.Context, existing domainevent.Event, series rs.RecurringEventSeries,
) error {
	if err := endSeriesBefore(ctx, c.seriesRepo, series, existing.StartAt()); err != nil {
		return err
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
