// Package ownedevent finds an event on behalf of its owner.
package ownedevent

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/event"
)

type Finder struct {
	repo   event.Repository
	logger *slog.Logger
}

func NewFinder(repo event.Repository, logger *slog.Logger) *Finder {
	return &Finder{repo: repo, logger: logger}
}

// Find finds the event with the given id and verifies that userID is its
// owner. A mismatch is reported as event.ErrEventNotFound, the same error
// returned when the event does not exist at all, so callers never leak an
// event's existence to a non-owner.
func (f *Finder) Find(ctx context.Context, id, userID uuid.UUID) (event.Event, error) {
	return f.find(ctx, f.repo.FindByID, id, userID)
}

// FindForUpdate is Find with the event row locked, for a caller that writes
// back what it read (see event.Repository.FindByIDForUpdate).
func (f *Finder) FindForUpdate(ctx context.Context, id, userID uuid.UUID) (event.Event, error) {
	return f.find(ctx, f.repo.FindByIDForUpdate, id, userID)
}

func (f *Finder) find(
	ctx context.Context,
	find func(ctx context.Context, id uuid.UUID) (event.Event, error),
	id, userID uuid.UUID,
) (event.Event, error) {
	ev, err := find(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("find event: %w", err)
	}
	if ev.UserID() != userID {
		f.logger.Warn("attempted to access event owned by another user",
			"event_id", id, "user_id", userID, "owner_id", ev.UserID())
		return nil, event.ErrEventNotFound
	}
	return ev, nil
}
