package event_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	eventuc "github.com/Haya372/ai-trial/backend/usecase/event"
)

func TestSearchEventsQuery_Execute_PassesFilterWithLimit100(t *testing.T) {
	userID := uuid.New()
	todayStartAt := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	var got eventuc.SearchFilter
	stub := &stubQueryService{
		searchFn: func(_ context.Context, filter eventuc.SearchFilter) (eventuc.SearchResult, error) {
			got = filter
			return eventuc.SearchResult{}, nil
		},
	}

	q := eventuc.NewSearchEventsQuery(stub)
	if _, err := q.Execute(context.Background(), userID, eventuc.SearchEventsInput{
		Keyword:      "weekly sync",
		TodayStartAt: todayStartAt,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := eventuc.SearchFilter{UserID: userID, Keyword: "weekly sync", TodayStartAt: todayStartAt, Limit: 100}
	if got != want {
		t.Errorf("filter mismatch: got %+v, want %+v", got, want)
	}
}

func TestSearchEventsQuery_Execute_ReturnsResult(t *testing.T) {
	eventID := uuid.New()
	stub := &stubQueryService{
		searchFn: func(context.Context, eventuc.SearchFilter) (eventuc.SearchResult, error) {
			return eventuc.SearchResult{
				Events:  []eventuc.EventReadModel{{ID: eventID, Title: "Search hit"}},
				HasMore: true,
			}, nil
		},
	}

	q := eventuc.NewSearchEventsQuery(stub)
	result, err := q.Execute(context.Background(), uuid.New(), eventuc.SearchEventsInput{Keyword: "meeting"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Events) != 1 || result.Events[0].ID != eventID {
		t.Errorf("events mismatch: got %+v", result.Events)
	}
	if !result.HasMore {
		t.Error("expected HasMore to be true")
	}
}

var errSearchQuery = errors.New("db down")

func TestSearchEventsQuery_Execute_WrapsQueryServiceError(t *testing.T) {
	stub := &stubQueryService{
		searchFn: func(context.Context, eventuc.SearchFilter) (eventuc.SearchResult, error) {
			return eventuc.SearchResult{}, errSearchQuery
		},
	}

	q := eventuc.NewSearchEventsQuery(stub)
	_, err := q.Execute(context.Background(), uuid.New(), eventuc.SearchEventsInput{Keyword: "x"})
	if !errors.Is(err, errSearchQuery) {
		t.Errorf("expected wrapped query error, got %v", err)
	}
}
