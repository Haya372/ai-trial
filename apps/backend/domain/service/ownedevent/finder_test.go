package ownedevent_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/event"
	eventmock "github.com/Haya372/ai-trial/backend/domain/event/generated"
	"github.com/Haya372/ai-trial/backend/domain/service/ownedevent"
)

var testLogger = slog.New(slog.DiscardHandler)

func TestFinder_Find_Owner_ReturnsEvent(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := eventmock.NewMockRepository(ctrl)

	userID := uuid.New()
	eventID := uuid.New()
	start := time.Now().UTC()
	end := start.Add(time.Hour)
	ev, err := event.New(eventID, userID, "Meeting", "", start, end, "", "")
	if err != nil {
		t.Fatalf("event.New: %v", err)
	}

	repo.EXPECT().FindByID(gomock.Any(), eventID).Return(ev, nil)

	got, err := ownedevent.NewFinder(repo, testLogger).Find(context.Background(), eventID, userID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID() != eventID {
		t.Errorf("ID mismatch: got %v, want %v", got.ID(), eventID)
	}
}

func TestFinder_Find_NotFound_ReturnsEventNotFoundError(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := eventmock.NewMockRepository(ctrl)

	eventID := uuid.New()
	repo.EXPECT().FindByID(gomock.Any(), eventID).Return(nil, event.ErrEventNotFound)

	_, err := ownedevent.NewFinder(repo, testLogger).Find(context.Background(), eventID, uuid.New())
	if !errors.Is(err, event.ErrEventNotFound) {
		t.Errorf("expected ErrEventNotFound, got %v", err)
	}
}

func TestFinder_Find_NotOwner_ReturnsEventNotFoundError(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := eventmock.NewMockRepository(ctrl)

	ownerID := uuid.New()
	otherUserID := uuid.New()
	eventID := uuid.New()
	start := time.Now().UTC()
	end := start.Add(time.Hour)
	ev, err := event.New(eventID, ownerID, "Meeting", "", start, end, "", "")
	if err != nil {
		t.Fatalf("event.New: %v", err)
	}

	repo.EXPECT().FindByID(gomock.Any(), eventID).Return(ev, nil)

	// Ownership mismatches are reported the same way as a missing event
	// to avoid leaking event existence to non-owners.
	_, err = ownedevent.NewFinder(repo, testLogger).Find(context.Background(), eventID, otherUserID)
	if !errors.Is(err, event.ErrEventNotFound) {
		t.Errorf("expected ErrEventNotFound, got %v", err)
	}
}

func TestFinder_FindForUpdate_Owner_ReturnsEventFromLockingRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := eventmock.NewMockRepository(ctrl)

	userID := uuid.New()
	eventID := uuid.New()
	start := time.Now().UTC()
	ev, err := event.New(eventID, userID, "Meeting", "", start, start.Add(time.Hour), "", "")
	if err != nil {
		t.Fatalf("event.New: %v", err)
	}

	repo.EXPECT().FindByIDForUpdate(gomock.Any(), eventID).Return(ev, nil)

	got, err := ownedevent.NewFinder(repo, testLogger).FindForUpdate(context.Background(), eventID, userID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID() != eventID {
		t.Errorf("ID mismatch: got %v, want %v", got.ID(), eventID)
	}
}

func TestFinder_FindForUpdate_NotOwner_ReturnsEventNotFoundError(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := eventmock.NewMockRepository(ctrl)

	eventID := uuid.New()
	start := time.Now().UTC()
	ev, err := event.New(eventID, uuid.New(), "Meeting", "", start, start.Add(time.Hour), "", "")
	if err != nil {
		t.Fatalf("event.New: %v", err)
	}

	repo.EXPECT().FindByIDForUpdate(gomock.Any(), eventID).Return(ev, nil)

	_, err = ownedevent.NewFinder(repo, testLogger).FindForUpdate(context.Background(), eventID, uuid.New())
	if !errors.Is(err, event.ErrEventNotFound) {
		t.Errorf("expected ErrEventNotFound, got %v", err)
	}
}
