package event

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// searchEventsLimit caps results so a 10,000-event user still sees them
// within 2 seconds, and because a longer list cannot be scanned by eye (SPEC-013).
const searchEventsLimit = 100

type SearchEventsInput struct {
	// Keyword must already be trimmed and length-checked by the caller (SPEC-013
	// assigns the length check to the interface layer).
	Keyword      string
	TodayStartAt time.Time
}

type SearchEventsQuery struct {
	queryService QueryService
}

func NewSearchEventsQuery(s QueryService) *SearchEventsQuery {
	return &SearchEventsQuery{queryService: s}
}

func (q *SearchEventsQuery) Execute(ctx context.Context, userID uuid.UUID, in SearchEventsInput) (SearchResult, error) {
	result, err := q.queryService.Search(ctx, SearchFilter{
		UserID:       userID,
		Keyword:      in.Keyword,
		TodayStartAt: in.TodayStartAt,
		Limit:        searchEventsLimit,
	})
	if err != nil {
		return SearchResult{}, fmt.Errorf("search events: %w", err)
	}
	return result, nil
}
