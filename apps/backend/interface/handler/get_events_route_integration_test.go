//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func insertRouteTestEventSubscription(t *testing.T, eventID, userID string) string {
	t.Helper()
	var id string
	err := routeTestPool.QueryRow(context.Background(),
		"INSERT INTO event_subscriptions (event_id, user_id) VALUES ($1, $2) RETURNING id",
		eventID, userID,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert event subscription: %v", err)
	}
	return id
}

func getEventTitles(t *testing.T, router *chi.Mux, cookie *http.Cookie, path string) []string {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Events []struct {
			Title string `json:"title"`
		} `json:"events"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	titles := make([]string, len(body.Events))
	for i, e := range body.Events {
		titles[i] = e.Title
	}
	return titles
}

func mustLoadJST(t *testing.T) *time.Location {
	t.Helper()
	jst, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatalf("load Asia/Tokyo: %v", err)
	}
	return jst
}

// クライアントがJSTのローカル0時をUTCに変換して送ったときに、月ビューの境界をまたぐ予定が
// 正しい月にだけ含まれることを確認する（Issue #350）。
func TestRoute_GetEvents_jstMonthBoundary(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	jst := mustLoadJST(t)

	cookie := signupAndGetCookie(t, router, "events-jst-month@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	// 2026-11-01 05:00 JST = 2026-10-31 20:00 UTC
	start := time.Date(2026, 11, 1, 5, 0, 0, 0, jst)
	insertRouteTestEvent(t, userID, "Nov 1 early morning", start, start.Add(time.Hour))

	novTitles := getEventTitles(t, router, cookie, eventsRangePath(
		time.Date(2026, 11, 1, 0, 0, 0, 0, jst), time.Date(2026, 12, 1, 0, 0, 0, 0, jst)))
	if len(novTitles) != 1 || novTitles[0] != "Nov 1 early morning" {
		t.Errorf("expected event in November view, got %v", novTitles)
	}

	octTitles := getEventTitles(t, router, cookie, eventsRangePath(
		time.Date(2026, 10, 1, 0, 0, 0, 0, jst), time.Date(2026, 11, 1, 0, 0, 0, 0, jst)))
	if len(octTitles) != 0 {
		t.Errorf("expected no events in October view, got %v", octTitles)
	}
}

// 週ビュー（日曜始まり）の境界の前後にある予定が、正しい週にだけ含まれることを確認する（Issue #350）。
func TestRoute_GetEvents_jstWeekBoundary(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	jst := mustLoadJST(t)

	cookie := signupAndGetCookie(t, router, "events-jst-week@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	// 対象週: 2026-11-08（日）〜 2026-11-14（土）JST
	sunEarly := time.Date(2026, 11, 8, 3, 0, 0, 0, jst)
	satLate := time.Date(2026, 11, 14, 23, 0, 0, 0, jst)
	nextSunEarly := time.Date(2026, 11, 15, 0, 30, 0, 0, jst)
	insertRouteTestEvent(t, userID, "Sun early", sunEarly, sunEarly.Add(30*time.Minute))
	insertRouteTestEvent(t, userID, "Sat late", satLate, satLate.Add(30*time.Minute))
	insertRouteTestEvent(t, userID, "Next Sun early", nextSunEarly, nextSunEarly.Add(30*time.Minute))

	tests := []struct {
		name       string
		weekStart  time.Time
		wantTitles []string
	}{
		{"previous week", time.Date(2026, 11, 1, 0, 0, 0, 0, jst), nil},
		{"target week", time.Date(2026, 11, 8, 0, 0, 0, 0, jst), []string{"Sun early", "Sat late"}},
		{"next week", time.Date(2026, 11, 15, 0, 0, 0, 0, jst), []string{"Next Sun early"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getEventTitles(t, router, cookie, eventsRangePath(tt.weekStart, tt.weekStart.AddDate(0, 0, 7)))
			if len(got) != len(tt.wantTitles) {
				t.Fatalf("expected %v, got %v", tt.wantTitles, got)
			}
			for i := range got {
				if got[i] != tt.wantTitles[i] {
					t.Errorf("expected %v, got %v", tt.wantTitles, got)
				}
			}
		})
	}
}

func TestRoute_GetEvents_returnsDatetimesInUTC(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "events-utc-response@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	start := time.Date(2026, 10, 31, 20, 0, 0, 0, time.UTC)
	insertRouteTestEvent(t, userID, "UTC response", start, start.Add(time.Hour))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		eventsRangePath(start.Add(-time.Hour), start.Add(2*time.Hour)), nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Events []struct {
			StartAt string `json:"startAt"`
			EndAt   string `json:"endAt"`
		} `json:"events"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(body.Events))
	}
	if body.Events[0].StartAt != "2026-10-31T20:00:00Z" {
		t.Errorf("startAt mismatch: got %q", body.Events[0].StartAt)
	}
	if body.Events[0].EndAt != "2026-10-31T21:00:00Z" {
		t.Errorf("endAt mismatch: got %q", body.Events[0].EndAt)
	}
}

func TestRoute_GetEvents_offsetDatetime_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "events-offset@ex.com")

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		"/events?startAt=2026-11-01T00:00:00%2B09:00&endAt=2026-12-01T00:00:00%2B09:00", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_GetEvents_includesSubscribedEvent(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	ownerCookie := signupAndGetCookie(t, router, "events-sub-owner@ex.com")
	ownerID := getUserIDFromCookie(t, router, ownerCookie)
	viewerCookie := signupAndGetCookie(t, router, "events-sub-viewer@ex.com")
	viewerID := getUserIDFromCookie(t, router, viewerCookie)

	now := time.Now().UTC().Truncate(time.Second)
	ownEventID := insertRouteTestEvent(t, viewerID, "My own event", now, now.Add(time.Hour))
	sharedEventID := insertRouteTestEvent(t, ownerID, "Owner's shared meeting", now.Add(2*time.Hour), now.Add(3*time.Hour))
	subscriptionID := insertRouteTestEventSubscription(t, sharedEventID, viewerID)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		eventsRangePath(now.Add(-time.Hour), now.Add(24*time.Hour)), nil)
	req.AddCookie(viewerCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Events []struct {
			ID             string  `json:"id"`
			Title          string  `json:"title"`
			IsSubscribed   bool    `json:"isSubscribed"`
			SubscriptionID *string `json:"subscriptionId"`
		} `json:"events"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Events) != 2 {
		t.Fatalf("expected 2 events, got %d: %+v", len(body.Events), body.Events)
	}

	type eventSummary struct {
		Title          string
		IsSubscribed   bool
		SubscriptionID *string
	}
	byID := map[string]eventSummary{}
	for _, e := range body.Events {
		byID[e.ID] = eventSummary{e.Title, e.IsSubscribed, e.SubscriptionID}
	}
	own, ok := byID[ownEventID]
	if !ok {
		t.Fatalf("expected own event %s in response: %+v", ownEventID, body.Events)
	}
	if own.IsSubscribed {
		t.Errorf("expected own event isSubscribed=false, got true")
	}
	if own.SubscriptionID != nil {
		t.Errorf("expected own event subscriptionId=null, got %v", *own.SubscriptionID)
	}
	shared, ok := byID[sharedEventID]
	if !ok {
		t.Fatalf("expected subscribed event %s in response: %+v", sharedEventID, body.Events)
	}
	if shared.Title != "Owner's shared meeting" {
		t.Errorf("title mismatch: got %q", shared.Title)
	}
	if !shared.IsSubscribed {
		t.Errorf("expected subscribed event isSubscribed=true, got false")
	}
	if shared.SubscriptionID == nil || *shared.SubscriptionID != subscriptionID {
		t.Errorf("expected subscriptionId=%q, got %v", subscriptionID, shared.SubscriptionID)
	}
}

func TestRoute_GetEvents_excludesSubscriptionAfterSourceEventDeleted(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	ownerCookie := signupAndGetCookie(t, router, "events-sub-del-owner@ex.com")
	ownerID := getUserIDFromCookie(t, router, ownerCookie)
	viewerCookie := signupAndGetCookie(t, router, "events-sub-del-viewer@ex.com")
	viewerID := getUserIDFromCookie(t, router, viewerCookie)

	now := time.Now().UTC().Truncate(time.Second)
	sharedEventID := insertRouteTestEvent(t, ownerID, "To be deleted", now, now.Add(time.Hour))
	insertRouteTestEventSubscription(t, sharedEventID, viewerID)

	deleteReq := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/events/"+sharedEventID, nil)
	deleteReq.AddCookie(ownerCookie)
	deleteRec := httptest.NewRecorder()
	router.ServeHTTP(deleteRec, deleteReq)
	if deleteRec.Code != http.StatusNoContent {
		t.Fatalf("expected source event delete to return 204, got %d: %s", deleteRec.Code, deleteRec.Body.String())
	}

	if count := assertEventSubscriptionCountInDB(t, sharedEventID, viewerID); count != 0 {
		t.Fatalf("expected event_subscriptions row to be cascade-deleted, got count %d", count)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		eventsRangePath(now.Add(-time.Hour), now.Add(24*time.Hour)), nil)
	req.AddCookie(viewerCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Events []any `json:"events"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Events) != 0 {
		t.Errorf("expected deleted shared event to be absent, got %d events", len(body.Events))
	}
}

func TestRoute_GetEvents_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		"/events?startAt=2026-09-01T00:00:00Z&endAt=2026-10-01T00:00:00Z", nil)
	if code := responseCode(t, router, req); code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", code)
	}
}

func TestRoute_GetEvents_missingQueryParams_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "events-noparam@ex.com")

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/events", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_GetEvents_returnsOnlyAuthenticatedUsersEvents(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie1 := signupAndGetCookie(t, router, "user1-events@ex.com")
	cookie2 := signupAndGetCookie(t, router, "user2-events@ex.com")

	userID1 := getUserIDFromCookie(t, router, cookie1)

	now := time.Now().UTC().Truncate(time.Second)
	insertRouteTestEvent(t, userID1, "User1 meeting", now, now.Add(time.Hour))
	insertRouteTestEvent(t, getUserIDFromCookie(t, router, cookie2), "User2 meeting", now, now.Add(time.Hour))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		eventsRangePath(now.Add(-time.Hour), now.Add(24*time.Hour)), nil)
	req.AddCookie(cookie1)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Events []struct {
			Title string `json:"title"`
		} `json:"events"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(body.Events))
	}
	if body.Events[0].Title != "User1 meeting" {
		t.Errorf("title mismatch: got %q", body.Events[0].Title)
	}
}

func TestRoute_GetEvents_includesLocationAndUrl(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "events-location-url@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	now := time.Now().UTC().Truncate(time.Second)
	_, err := routeTestPool.Exec(context.Background(),
		`INSERT INTO events (user_id, title, start_at, end_at, location, url)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		userID, "Event with location and url", now, now.Add(time.Hour), "Tokyo Office", "https://example.com/meeting",
	)
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		eventsRangePath(now.Add(-time.Hour), now.Add(24*time.Hour)), nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Events []struct {
			Title    string `json:"title"`
			Location string `json:"location"`
			URL      string `json:"url"`
		} `json:"events"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(body.Events))
	}
	if body.Events[0].Location != "Tokyo Office" {
		t.Errorf("location mismatch: got %q", body.Events[0].Location)
	}
	if body.Events[0].URL != "https://example.com/meeting" {
		t.Errorf("url mismatch: got %q", body.Events[0].URL)
	}
}

func TestRoute_GetEvents_returnsEmptyListWhenNoEvents(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "empty-events@ex.com")

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		"/events?startAt=2026-09-01T00:00:00Z&endAt=2026-10-01T00:00:00Z", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Events []any `json:"events"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Events) != 0 {
		t.Errorf("expected empty events, got %d", len(body.Events))
	}
}

// GET /events returns, for every occurrence, the same recurringSeries that
// POST /events returned when the series was created.
func TestRoute_GetEvents_returnsRecurringSeriesOfEachOccurrence(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "get-events-series@ex.com")

	start := time.Date(2027, 1, 4, 1, 0, 0, 0, time.UTC)
	created := postDailyCount3Series(t, router, cookie, start)
	oneOffStart := start.Add(3 * time.Hour)
	oneOffID := insertRouteTestEvent(t, getUserIDFromCookie(t, router, cookie), "One-off",
		oneOffStart, oneOffStart.Add(time.Hour))

	events := getEventsWithSeries(t, router, cookie, start.Add(-time.Hour), start.AddDate(0, 0, 3))
	if len(events) != 4 {
		t.Fatalf("expected 3 occurrences and 1 one-off event, got %d", len(events))
	}
	for _, e := range events {
		if e.ID == oneOffID {
			if string(e.RecurringSeries) != jsonNull {
				t.Errorf("expected null recurringSeries for one-off event, got %s", e.RecurringSeries)
			}
			continue
		}
		assertJSONEqual(t, e.RecurringSeries, string(created.RecurringSeries))
	}
}

// A subscriber must not see the owner's series of a subscribed occurrence.
func TestRoute_GetEvents_subscribedOccurrence_returnsNullRecurringSeries(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	ownerCookie := signupAndGetCookie(t, router, "series-owner@ex.com")
	subscriberCookie := signupAndGetCookie(t, router, "series-subscriber@ex.com")

	start := time.Date(2027, 1, 4, 1, 0, 0, 0, time.UTC)
	created := postDailyCount3Series(t, router, ownerCookie, start)
	insertRouteTestEventSubscription(t, created.ID, getUserIDFromCookie(t, router, subscriberCookie))

	events := getEventsWithSeries(t, router, subscriberCookie, start.Add(-time.Hour), start.AddDate(0, 0, 3))
	if len(events) != 1 {
		t.Fatalf("expected only the subscribed occurrence, got %d", len(events))
	}
	if events[0].ID != created.ID {
		t.Fatalf("expected subscribed occurrence %s, got %s", created.ID, events[0].ID)
	}
	if string(events[0].RecurringSeries) != jsonNull {
		t.Errorf("expected null recurringSeries for subscribed event, got %s", events[0].RecurringSeries)
	}
}
