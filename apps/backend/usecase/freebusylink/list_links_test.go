package freebusylink_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

var (
	testNow      = time.Date(2026, time.December, 25, 12, 0, 0, 0, time.UTC)
	errDBFailure = errors.New("db failure")
)

type stubLinkQueryService struct {
	fn func(ctx context.Context, userID uuid.UUID, now time.Time) ([]freebusylinkuc.LinkReadModel, error)
}

func (s *stubLinkQueryService) ListActiveByUser(
	ctx context.Context, userID uuid.UUID, now time.Time,
) ([]freebusylinkuc.LinkReadModel, error) {
	return s.fn(ctx, userID, now)
}

func TestListLinksQuery_Execute_ReturnsActiveLinksOfUserAtClockNow(t *testing.T) {
	userID := uuid.New()
	want := []freebusylinkuc.LinkReadModel{
		{ID: uuid.New(), RecipientNote: "Sample Inc.", Weekdays: []int{1, 3}, StartMinute: 540, EndMinute: 1080},
		{ID: uuid.New(), Weekdays: []int{7}, StartMinute: 0, EndMinute: 1440},
	}
	qs := &stubLinkQueryService{
		fn: func(_ context.Context, gotUserID uuid.UUID, gotNow time.Time) ([]freebusylinkuc.LinkReadModel, error) {
			if gotUserID != userID {
				t.Errorf("userID: got %v, want %v", gotUserID, userID)
			}
			if !gotNow.Equal(testNow) {
				t.Errorf("now: got %v, want %v", gotNow, testNow)
			}
			return want, nil
		},
	}

	got, err := freebusylinkuc.NewListLinksQuery(qs, testutil.FixedClock{Time: testNow}).
		Execute(context.Background(), userID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links: got %+v, want %+v", got, want)
	}
}

func TestListLinksQuery_Execute_WrapsQueryServiceError(t *testing.T) {
	qs := &stubLinkQueryService{
		fn: func(context.Context, uuid.UUID, time.Time) ([]freebusylinkuc.LinkReadModel, error) {
			return nil, errDBFailure
		},
	}

	_, err := freebusylinkuc.NewListLinksQuery(qs, testutil.FixedClock{Time: testNow}).
		Execute(context.Background(), uuid.New())
	if !errors.Is(err, errDBFailure) {
		t.Fatalf("error: got %v, want wrapping %v", err, errDBFailure)
	}
}
