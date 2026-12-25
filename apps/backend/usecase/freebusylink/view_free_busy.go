package freebusylink

import (
	"context"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type ViewFreeBusyOutput struct {
	PublisherDisplayName string
	Timezone             string
	StartMinute          int
	EndMinute            int
	// Days is never nil so the API returns [] rather than null when nothing
	// is left to show (SPEC-015).
	Days []freebusylink.DaySlots
}

type ViewFreeBusyQuery struct {
	linkQuery ViewLinkQueryService
	busyQuery BusyQueryService
	clock     usecase.Clock
}

func NewViewFreeBusyQuery(l ViewLinkQueryService, b BusyQueryService, c usecase.Clock) *ViewFreeBusyQuery {
	return &ViewFreeBusyQuery{linkQuery: l, busyQuery: b, clock: c}
}

func (q *ViewFreeBusyQuery) Execute(ctx context.Context, token freebusylink.Token) (ViewFreeBusyOutput, error) {
	// One reading of the clock for both the expiry and the visible part of
	// each window, so they never disagree (SPEC-015).
	now := q.clock.Now()
	view, err := q.linkQuery.FindViewByTokenHash(ctx, token.Hash())
	if err != nil {
		return ViewFreeBusyOutput{}, fmt.Errorf("find free busy link: %w", err)
	}
	l := view.Link
	if l.IsExpired(now) {
		return ViewFreeBusyOutput{}, freebusylink.ErrFreeBusyLinkExpired
	}

	out := ViewFreeBusyOutput{
		PublisherDisplayName: view.PublisherDisplayName,
		Timezone:             l.Timezone().Name(),
		StartMinute:          l.TimeWindow().StartMinute(),
		EndMinute:            l.TimeWindow().EndMinute(),
		Days:                 []freebusylink.DaySlots{},
	}
	windows := l.Windows()
	if len(windows) == 0 {
		return out, nil
	}
	// Windows are in date order and never overlap, so the first and last
	// bound every window; fetching only that range keeps the query small
	// (SPEC-015).
	events, err := q.busyQuery.ListBusyIntervals(
		ctx, l.UserID(), windows[0].StartAt, windows[len(windows)-1].EndAt)
	if err != nil {
		return ViewFreeBusyOutput{}, fmt.Errorf("list busy intervals: %w", err)
	}
	if days := freebusylink.BuildDaySlots(windows, events, now); days != nil {
		out.Days = days
	}
	return out, nil
}
