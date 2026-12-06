//go:build integration

package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	eventuc "github.com/Haya372/ai-trial/backend/usecase/event"
)

// searchToday is the todayStartAt used by every search test.
var searchToday = time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)

const searchLimit = 100

func searchEvents(t *testing.T, userID uuid.UUID, keyword string) eventuc.SearchResult {
	t.Helper()
	return searchEventsWithLimit(t, userID, keyword, searchLimit)
}

func searchEventsWithLimit(t *testing.T, userID uuid.UUID, keyword string, limit int) eventuc.SearchResult {
	t.Helper()
	repo := repository.NewEventQueryRepository(testPool, testLogger, testTracerProvider)
	res, err := repo.Search(context.Background(), eventuc.SearchFilter{
		UserID: userID, Keyword: keyword, TodayStartAt: searchToday, Limit: limit,
	})
	if err != nil {
		t.Fatalf("search events: %v", err)
	}
	return res
}

// insertSearchEvent inserts a one-hour event starting at start. A non-nil
// seriesID makes it an occurrence of that series.
func insertSearchEvent(t *testing.T, userID uuid.UUID, title string, start time.Time, seriesID *uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := testPool.QueryRow(context.Background(),
		`INSERT INTO events (user_id, title, start_at, end_at, series_id)
		 VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		userID, title, start, start.Add(time.Hour), seriesID,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}
	return id
}

func insertSubscription(t *testing.T, eventID, userID uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := testPool.QueryRow(context.Background(),
		"INSERT INTO event_subscriptions (event_id, user_id) VALUES ($1, $2) RETURNING id",
		eventID, userID,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert subscription: %v", err)
	}
	return id
}

func searchIDs(res eventuc.SearchResult) []uuid.UUID {
	ids := make([]uuid.UUID, len(res.Events))
	for i, e := range res.Events {
		ids[i] = e.ID
	}
	return ids
}

func assertSearchIDs(t *testing.T, res eventuc.SearchResult, want ...uuid.UUID) {
	t.Helper()
	got := searchIDs(res)
	if len(got) != len(want) {
		t.Fatalf("expected %d events %v, got %d %v", len(want), want, len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("events[%d]: got %v, want %v (all: %v)", i, got[i], want[i], got)
		}
	}
}

func day(n int) time.Time {
	return searchToday.AddDate(0, 0, n).Add(10 * time.Hour)
}

func TestEventQueryRepository_Search_MatchesTitleSubstringIgnoringCase(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	hit := insertSearchEvent(t, u.ID(), "Weekly MEETING", day(1), nil)
	insertSearchEvent(t, u.ID(), "Lunch", day(2), nil)

	assertSearchIDs(t, searchEvents(t, u.ID(), "meet"), hit)
}

func TestEventQueryRepository_Search_MatchesTagNameOfOwnEvent(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	work := createTestTag(t, u.ID(), "Project-X")
	hit := insertSearchEvent(t, u.ID(), "Lunch", day(1), nil)
	insertEventTag(t, hit, work.ID(), 1)
	insertSearchEvent(t, u.ID(), "Dinner", day(2), nil)

	res := searchEvents(t, u.ID(), "project-x")
	assertSearchIDs(t, res, hit)
	if len(res.Events[0].Tags) != 1 || res.Events[0].Tags[0].ID != work.ID() {
		t.Errorf("expected the event's tags to be returned, got %+v", res.Events[0].Tags)
	}
}

func TestEventQueryRepository_Search_ReturnsEventOnceWhenTitleAndTagsMatch(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	tag1 := createTestTag(t, u.ID(), "review-a")
	tag2 := createTestTag(t, u.ID(), "review-b")
	hit := insertSearchEvent(t, u.ID(), "Code review", day(1), nil)
	insertEventTag(t, hit, tag1.ID(), 1)
	insertEventTag(t, hit, tag2.ID(), 2)

	res := searchEvents(t, u.ID(), "review")
	assertSearchIDs(t, res, hit)
	if len(res.Events[0].Tags) != 2 {
		t.Errorf("expected all 2 tags in position order, got %+v", res.Events[0].Tags)
	} else if res.Events[0].Tags[0].ID != tag1.ID() || res.Events[0].Tags[1].ID != tag2.ID() {
		t.Errorf("tags out of position order: %+v", res.Events[0].Tags)
	}
}

func TestEventQueryRepository_Search_TreatsLikeMetacharactersLiterally(t *testing.T) {
	cases := map[string]struct {
		keyword string
		hit     string
		miss    string
	}{
		"percent":    {keyword: "50%", hit: "50% off", miss: "500 people"},
		"underscore": {keyword: "a_b", hit: "a_b sync", miss: "axb sync"},
		"backslash":  {keyword: `a\b`, hit: `a\b path`, miss: "ab path"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			setupTest(t)
			u := createTestUser(t)
			hit := insertSearchEvent(t, u.ID(), tc.hit, day(1), nil)
			insertSearchEvent(t, u.ID(), tc.miss, day(2), nil)

			assertSearchIDs(t, searchEvents(t, u.ID(), tc.keyword), hit)
		})
	}
}

func TestEventQueryRepository_Search_ExcludesOtherUsersEvents(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	other := createTestUser(t)
	mine := insertSearchEvent(t, u.ID(), "Standup", day(1), nil)
	insertSearchEvent(t, other.ID(), "Standup", day(1), nil)
	otherTag := createTestTag(t, other.ID(), "standup")
	otherTagged := insertSearchEvent(t, other.ID(), "Lunch", day(2), nil)
	insertEventTag(t, otherTagged, otherTag.ID(), 1)

	assertSearchIDs(t, searchEvents(t, u.ID(), "standup"), mine)
}

func TestEventQueryRepository_Search_ReturnsSubscribedEventMatchedByTitle(t *testing.T) {
	setupTest(t)
	owner := createTestUser(t)
	u := createTestUser(t)
	shared := insertSearchEvent(t, owner.ID(), "Team offsite", day(1), nil)
	subID := insertSubscription(t, shared, u.ID())

	res := searchEvents(t, u.ID(), "offsite")
	assertSearchIDs(t, res, shared)
	got := res.Events[0]
	if !got.IsSubscribed {
		t.Error("expected IsSubscribed to be true")
	}
	if got.SubscriptionID == nil || *got.SubscriptionID != subID {
		t.Errorf("SubscriptionID: got %v, want %v", got.SubscriptionID, subID)
	}
}

func TestEventQueryRepository_Search_HidesOwnerTagsAndSeriesOfSubscribedEvent(t *testing.T) {
	setupTest(t)
	owner := createTestUser(t)
	u := createTestUser(t)
	seriesID := insertSeries(t, owner.ID())
	ownerTag := createTestTag(t, owner.ID(), "offsite-tag")
	titled := insertSearchEvent(t, owner.ID(), "Offsite", day(1), &seriesID)
	insertEventTag(t, titled, ownerTag.ID(), 1)
	insertSubscription(t, titled, u.ID())
	// Matches only through the owner's tag, which subscribers cannot see.
	tagOnly := insertSearchEvent(t, owner.ID(), "Lunch", day(2), nil)
	insertEventTag(t, tagOnly, ownerTag.ID(), 1)
	insertSubscription(t, tagOnly, u.ID())

	res := searchEvents(t, u.ID(), "offsite")
	assertSearchIDs(t, res, titled)
	if len(res.Events[0].Tags) != 0 {
		t.Errorf("expected no tags on a subscribed event, got %+v", res.Events[0].Tags)
	}
	if res.Events[0].RecurringSeries != nil {
		t.Errorf("expected no series on a subscribed event, got %+v", res.Events[0].RecurringSeries)
	}
}

func TestEventQueryRepository_Search_ReturnsEachSubscribedOccurrenceSeparately(t *testing.T) {
	setupTest(t)
	owner := createTestUser(t)
	u := createTestUser(t)
	seriesID := insertSeries(t, owner.ID())
	first := insertSearchEvent(t, owner.ID(), "Yoga", day(1), &seriesID)
	second := insertSearchEvent(t, owner.ID(), "Yoga", day(8), &seriesID)
	insertSubscription(t, first, u.ID())
	insertSubscription(t, second, u.ID())

	assertSearchIDs(t, searchEvents(t, u.ID(), "yoga"), first, second)
}

func TestEventQueryRepository_Search_RepresentsSeriesByEarliestUpcomingOccurrence(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	seriesID := insertSeries(t, u.ID())
	insertSearchEvent(t, u.ID(), "Standup", day(-7), &seriesID)
	insertSearchEvent(t, u.ID(), "Standup", day(-1), &seriesID)
	// Starts exactly at todayStartAt: the boundary is inclusive, so upcoming.
	next := insertSearchEvent(t, u.ID(), "Standup", searchToday, &seriesID)
	insertSearchEvent(t, u.ID(), "Standup", day(7), &seriesID)

	res := searchEvents(t, u.ID(), "standup")
	assertSearchIDs(t, res, next)
	if res.Events[0].RecurringSeries == nil || res.Events[0].RecurringSeries.ID != seriesID {
		t.Errorf("expected RecurringSeries %v, got %+v", seriesID, res.Events[0].RecurringSeries)
	}
}

func TestEventQueryRepository_Search_RepresentsEndedSeriesByLatestOccurrence(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	seriesID := insertSeries(t, u.ID())
	insertSearchEvent(t, u.ID(), "Standup", day(-14), &seriesID)
	last := insertSearchEvent(t, u.ID(), "Standup", day(-7), &seriesID)

	assertSearchIDs(t, searchEvents(t, u.ID(), "standup"), last)
}

func TestEventQueryRepository_Search_PicksRepresentativeOnlyAmongMatchingOccurrences(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	tg := createTestTag(t, u.ID(), "focus")
	seriesID := insertSeries(t, u.ID())
	insertSearchEvent(t, u.ID(), "Block", day(1), &seriesID)
	tagged := insertSearchEvent(t, u.ID(), "Block", day(8), &seriesID)
	insertEventTag(t, tagged, tg.ID(), 1)

	assertSearchIDs(t, searchEvents(t, u.ID(), "focus"), tagged)
}

func TestEventQueryRepository_Search_ReturnsDetachedOccurrenceSeparately(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	seriesID := insertSeries(t, u.ID())
	rep := insertSearchEvent(t, u.ID(), "Standup", day(1), &seriesID)
	insertSearchEvent(t, u.ID(), "Standup", day(8), &seriesID)
	detached := insertSearchEvent(t, u.ID(), "Standup (moved)", day(3), nil)

	assertSearchIDs(t, searchEvents(t, u.ID(), "standup"), rep, detached)
}

func TestEventQueryRepository_Search_ReturnsSplitSeriesSeparately(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	before := insertSeries(t, u.ID())
	after := insertSeries(t, u.ID())
	repBefore := insertSearchEvent(t, u.ID(), "Standup", day(1), &before)
	repAfter := insertSearchEvent(t, u.ID(), "Standup", day(2), &after)
	insertSearchEvent(t, u.ID(), "Standup", day(9), &after)

	assertSearchIDs(t, searchEvents(t, u.ID(), "standup"), repBefore, repAfter)
}

func TestEventQueryRepository_Search_OrdersUpcomingAscendingThenPastDescending(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	past2 := insertSearchEvent(t, u.ID(), "Sync", day(-5), nil)
	future2 := insertSearchEvent(t, u.ID(), "Sync", day(5), nil)
	past1 := insertSearchEvent(t, u.ID(), "Sync", day(-1), nil)
	future1 := insertSearchEvent(t, u.ID(), "Sync", day(1), nil)
	// Starts before todayStartAt and ends at it: classified by start, so past.
	ongoing := insertSearchEvent(t, u.ID(), "Sync", searchToday.Add(-time.Hour), nil)

	assertSearchIDs(t, searchEvents(t, u.ID(), "sync"), future1, future2, ongoing, past1, past2)
}

func TestEventQueryRepository_Search_BreaksStartTiesByTitleThenID(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	b := insertSearchEvent(t, u.ID(), "Sync B", day(1), nil)
	a := insertSearchEvent(t, u.ID(), "Sync A", day(1), nil)
	sameTitle1 := insertSearchEvent(t, u.ID(), "Sync C", day(1), nil)
	sameTitle2 := insertSearchEvent(t, u.ID(), "Sync C", day(1), nil)
	low, high := sameTitle1, sameTitle2
	if high.String() < low.String() {
		low, high = high, low
	}

	assertSearchIDs(t, searchEvents(t, u.ID(), "sync"), a, b, low, high)
}

func TestEventQueryRepository_Search_ReportsHasMoreBeyondLimit(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	e1 := insertSearchEvent(t, u.ID(), "Sync", day(1), nil)
	e2 := insertSearchEvent(t, u.ID(), "Sync", day(2), nil)

	exact := searchEventsWithLimit(t, u.ID(), "sync", 2)
	assertSearchIDs(t, exact, e1, e2)
	if exact.HasMore {
		t.Error("expected HasMore=false when results equal the limit")
	}

	insertSearchEvent(t, u.ID(), "Sync", day(3), nil)
	over := searchEventsWithLimit(t, u.ID(), "sync", 2)
	assertSearchIDs(t, over, e1, e2)
	if !over.HasMore {
		t.Error("expected HasMore=true when results exceed the limit")
	}
}

func TestEventQueryRepository_Search_LimitsByEventsNotTagRows(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	tag1 := createTestTag(t, u.ID(), "t1")
	tag2 := createTestTag(t, u.ID(), "t2")
	e1 := insertSearchEvent(t, u.ID(), "Sync", day(1), nil)
	insertEventTag(t, e1, tag1.ID(), 1)
	insertEventTag(t, e1, tag2.ID(), 2)
	e2 := insertSearchEvent(t, u.ID(), "Sync", day(2), nil)

	res := searchEventsWithLimit(t, u.ID(), "sync", 2)
	assertSearchIDs(t, res, e1, e2)
	if res.HasMore {
		t.Error("expected HasMore=false: tag rows must not count toward the limit")
	}
}

func TestEventQueryRepository_Search_NoMatchReturnsEmptySlice(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	insertSearchEvent(t, u.ID(), "Lunch", day(1), nil)

	res := searchEvents(t, u.ID(), "nothing")
	if res.Events == nil || len(res.Events) != 0 || res.HasMore {
		t.Errorf("expected empty non-nil events and HasMore=false, got %+v", res)
	}
}
