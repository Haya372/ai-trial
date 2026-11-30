package validshare_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/eventshare"
	eventsharemock "github.com/Haya372/ai-trial/backend/domain/eventshare/generated"
	"github.com/Haya372/ai-trial/backend/domain/service/validshare"
)

var testToken = eventshare.NewToken("tok")

func newShare(t *testing.T, expiresAt time.Time) eventshare.EventShare {
	t.Helper()
	s, err := eventshare.New(uuid.New(), uuid.New(), eventshare.NewTokenHash("hash"), expiresAt)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFinder_Find_NotFound_ReturnsEventShareNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := eventsharemock.NewMockRepository(ctrl)
	repo.EXPECT().FindByToken(gomock.Any(), testToken).Return(nil, eventshare.ErrEventShareNotFound)

	_, err := validshare.NewFinder(repo).Find(context.Background(), testToken)
	if !errors.Is(err, eventshare.ErrEventShareNotFound) {
		t.Errorf("expected ErrEventShareNotFound, got %v", err)
	}
}

func TestFinder_Find_Expired_ReturnsEventShareExpired(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := eventsharemock.NewMockRepository(ctrl)
	repo.EXPECT().FindByToken(gomock.Any(), testToken).Return(newShare(t, time.Now().Add(-time.Hour)), nil)

	_, err := validshare.NewFinder(repo).Find(context.Background(), testToken)
	if !errors.Is(err, eventshare.ErrEventShareExpired) {
		t.Errorf("expected ErrEventShareExpired, got %v", err)
	}
}

func TestFinder_Find_Valid_ReturnsShare(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := eventsharemock.NewMockRepository(ctrl)
	share := newShare(t, time.Now().Add(time.Hour))
	repo.EXPECT().FindByToken(gomock.Any(), testToken).Return(share, nil)

	got, err := validshare.NewFinder(repo).Find(context.Background(), testToken)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID() != share.ID() {
		t.Errorf("share ID: got %v, want %v", got.ID(), share.ID())
	}
}
