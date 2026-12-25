package freebusylink

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// LinkReadModel holds no token hash: the plain token and the view URL are
// returned only once, on issuance (SPEC-015).
type LinkReadModel struct {
	ID            uuid.UUID
	RecipientNote string
	StartDate     freebusylink.LocalDate
	EndDate       freebusylink.LocalDate
	// Weekdays are ISO numbers (1 = Monday to 7 = Sunday) in ascending order,
	// the form the API returns.
	Weekdays    []int
	StartMinute int
	EndMinute   int
	Timezone    string
	ExpiresAt   time.Time
	CreatedAt   time.Time
}

type ListLinksQuery struct {
	queryService LinkQueryService
	clock        usecase.Clock
}

func NewListLinksQuery(s LinkQueryService, c usecase.Clock) *ListLinksQuery {
	return &ListLinksQuery{queryService: s, clock: c}
}

func (q *ListLinksQuery) Execute(ctx context.Context, userID uuid.UUID) ([]LinkReadModel, error) {
	links, err := q.queryService.ListActiveByUser(ctx, userID, q.clock.Now())
	if err != nil {
		return nil, fmt.Errorf("list free busy links: %w", err)
	}
	return links, nil
}
