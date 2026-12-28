package event

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type ListFilter struct {
	UserID    uuid.UUID
	StartDate time.Time
	EndDate   time.Time
	// TagID, when non-nil, restricts the result to own events that have this
	// tag. Subscribed events are excluded when TagID is set.
	TagID *uuid.UUID
}

type SearchFilter struct {
	UserID uuid.UUID
	// Keyword must already be trimmed and length-checked by the caller. Pass
	// it raw: the implementation escapes LIKE metacharacters itself.
	Keyword string
	// TodayStartAt splits upcoming from past events and picks each series'
	// representative occurrence.
	TodayStartAt time.Time
	// Limit is the maximum number of events returned: a page size between 1
	// and a few hundred.
	Limit int
}

type SearchResult struct {
	// Events holds at most Limit events: those starting at or after
	// TodayStartAt by start time ascending, then the earlier ones by start
	// time descending.
	Events []EventReadModel
	// HasMore reports whether more than Limit events matched.
	HasMore bool
}

type QueryService interface {
	List(ctx context.Context, filter ListFilter) ([]EventReadModel, error)
	FindByID(ctx context.Context, id uuid.UUID) (EventReadModel, error)
	Search(ctx context.Context, filter SearchFilter) (SearchResult, error)
}
