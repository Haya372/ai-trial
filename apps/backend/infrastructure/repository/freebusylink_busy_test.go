//go:build integration

package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func listBusyIntervals(t *testing.T, userID uuid.UUID, from, to time.Time) []freebusylink.Interval {
	t.Helper()
	got, err := repository.NewFreeBusyQueryRepository(testPool, testTracerProvider).
		ListBusyIntervals(context.Background(), userID, from, to)
	if err != nil {
		t.Fatalf("ListBusyIntervals: %v", err)
	}
	return got
}

func insertSeriesOccurrence(t *testing.T, userID, seriesID uuid.UUID, start, end time.Time) {
	t.Helper()
	_, err := testPool.Exec(context.Background(),
		"INSERT INTO events (user_id, title, start_at, end_at, series_id) VALUES ($1, 'Standup', $2, $3, $4)",
		userID, start, end, seriesID,
	)
	if err != nil {
		t.Fatalf("insert series occurrence: %v", err)
	}
}

func assertIntervals(t *testing.T, got []freebusylink.Interval, want ...freebusylink.Interval) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("intervals: got %v, want %v", got, want)
	}
	for i := range want {
		if !got[i].StartAt.Equal(want[i].StartAt) || !got[i].EndAt.Equal(want[i].EndAt) {
			t.Errorf("interval[%d]: got %v, want %v", i, got[i], want[i])
		}
	}
}

func TestFreeBusyQueryRepository_ListBusyIntervals_ReturnsTheCalendarsEvents(t *testing.T) {
	setupTest(t)
	issuer := createTestUser(t)
	sharer := createTestUser(t)
	base := time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return base.Add(time.Duration(h) * time.Hour) }

	insertEvent(t, issuer.ID(), "Own", at(9), at(10))
	seriesID := insertSeries(t, issuer.ID())
	insertSeriesOccurrence(t, issuer.ID(), seriesID, at(11), at(12))
	shared := insertEvent(t, sharer.ID(), "Shared", at(13), at(14))
	insertSubscription(t, shared, issuer.ID())
	// Another user's event that the issuer has not subscribed to.
	insertEvent(t, sharer.ID(), "Not on the calendar", at(15), at(16))

	got := listBusyIntervals(t, issuer.ID(), at(0), at(24))
	assertIntervals(t, got,
		freebusylink.Interval{StartAt: at(9), EndAt: at(10)},
		freebusylink.Interval{StartAt: at(11), EndAt: at(12)},
		freebusylink.Interval{StartAt: at(13), EndAt: at(14)},
	)
}

// The range is half-open like ListEventsWithTagsByUserAndDateRange: an event
// that only touches a boundary is not busy within the range.
func TestFreeBusyQueryRepository_ListBusyIntervals_ReturnsOnlyOverlappingEvents(t *testing.T) {
	setupTest(t)
	issuer := createTestUser(t)
	sharer := createTestUser(t)
	base := time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return base.Add(time.Duration(h) * time.Hour) }
	from, to := at(9), at(18)

	insertEvent(t, issuer.ID(), "Ends at from", at(8), at(9))
	insertEvent(t, issuer.ID(), "Starts at to", at(18), at(19))
	insertEvent(t, issuer.ID(), "Overlaps from", at(8), at(10))
	insertEvent(t, issuer.ID(), "Overlaps to", at(17), at(19))
	shared := insertEvent(t, sharer.ID(), "Shared outside", at(19), at(20))
	insertSubscription(t, shared, issuer.ID())

	got := listBusyIntervals(t, issuer.ID(), from, to)
	assertIntervals(t, got,
		freebusylink.Interval{StartAt: at(8), EndAt: at(10)},
		freebusylink.Interval{StartAt: at(17), EndAt: at(19)},
	)
}

func TestFreeBusyQueryRepository_ListBusyIntervals_NoEventsReturnsEmpty(t *testing.T) {
	setupTest(t)
	issuer := createTestUser(t)
	from := time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC)

	if got := listBusyIntervals(t, issuer.ID(), from, from.Add(24*time.Hour)); len(got) != 0 {
		t.Fatalf("intervals: got %v, want none", got)
	}
}
