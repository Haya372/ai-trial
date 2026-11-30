//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/service/occurrencetarget"
	"github.com/Haya372/ai-trial/backend/domain/service/ownedevent"
	"github.com/Haya372/ai-trial/backend/domain/service/seriesexclusion"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	eventuc "github.com/Haya372/ai-trial/backend/usecase/event"
)

func buildEventTestRouter() *chi.Mux {
	logger := slog.New(slog.DiscardHandler)
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	eventQueryRepo := repository.NewEventQueryRepository(routeTestPool, logger, testTracerProvider)
	eventRepo := repository.NewEventRepository(routeTestPool, logger, testTracerProvider)
	tagRepo := repository.NewTagRepository(routeTestPool, logger, testTracerProvider)
	seriesRepo := repository.NewRecurringEventSeriesRepository(routeTestPool, logger, testTracerProvider)
	txMgr := db.NewPgxTxManager(routeTestPool)

	signup := authuc.NewSignupCommand(userRepo, sessRepo, txMgr, usecase.RealClock{})
	login := newRouteTestLoginCommand(userRepo, sessRepo, txMgr)
	logout := authuc.NewLogoutCommand(sessRepo)
	listEvents := eventuc.NewListEventsQuery(eventQueryRepo)
	createEvent := eventuc.NewCreateEventCommand(eventRepo, seriesRepo, tagRepo, txMgr)
	target := occurrencetarget.NewLocker(ownedevent.NewFinder(eventRepo, logger), seriesRepo)
	exclusion := seriesexclusion.NewDecider(seriesRepo)
	updateEvent := eventuc.NewUpdateEventCommand(eventRepo, seriesRepo, tagRepo, target, exclusion, txMgr)
	deleteEvent := eventuc.NewDeleteEventCommand(eventRepo, seriesRepo, target, exclusion, txMgr)

	auth := handler.NewAuthHandler(signup, login, logout, logger)
	ev := handler.NewEventHandler(listEvents, createEvent, updateEvent, deleteEvent, logger)

	r := chi.NewRouter()
	r.Post("/auth/signup", auth.Signup)
	r.Post("/auth/login", auth.Login)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/auth/me", auth.GetMe)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/events", ev.ServeHTTP)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/events", ev.CreateEvent)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Put("/events/{id}", ev.UpdateEvent)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/events/{id}", ev.DeleteEvent)
	return r
}

func insertRouteTestEvent(t *testing.T, userID, title string, start, end time.Time) string {
	t.Helper()
	var id string
	err := routeTestPool.QueryRow(context.Background(),
		"INSERT INTO events (user_id, title, start_at, end_at) VALUES ($1, $2, $3, $4) RETURNING id",
		userID, title, start, end,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}
	return id
}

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

func eventsRangePath(startAt, endAt time.Time) string {
	return fmt.Sprintf("/events?startAt=%s&endAt=%s",
		startAt.UTC().Format(time.RFC3339), endAt.UTC().Format(time.RFC3339))
}

func getEventTitles(t *testing.T, router *chi.Mux, cookie *http.Cookie, path string) []string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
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

	req := httptest.NewRequest(http.MethodGet, eventsRangePath(start.Add(-time.Hour), start.Add(2*time.Hour)), nil)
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

	req := httptest.NewRequest(http.MethodGet,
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

	req := httptest.NewRequest(http.MethodGet, eventsRangePath(now.Add(-time.Hour), now.Add(24*time.Hour)), nil)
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

	deleteReq := httptest.NewRequest(http.MethodDelete, "/events/"+sharedEventID, nil)
	deleteReq.AddCookie(ownerCookie)
	deleteRec := httptest.NewRecorder()
	router.ServeHTTP(deleteRec, deleteReq)
	if deleteRec.Code != http.StatusNoContent {
		t.Fatalf("expected source event delete to return 204, got %d: %s", deleteRec.Code, deleteRec.Body.String())
	}

	if count := assertEventSubscriptionCountInDB(t, sharedEventID, viewerID); count != 0 {
		t.Fatalf("expected event_subscriptions row to be cascade-deleted, got count %d", count)
	}

	req := httptest.NewRequest(http.MethodGet, eventsRangePath(now.Add(-time.Hour), now.Add(24*time.Hour)), nil)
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

	req := httptest.NewRequest(http.MethodGet, "/events?startAt=2026-09-01T00:00:00Z&endAt=2026-10-01T00:00:00Z", nil)
	if code := responseCode(t, router, req); code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", code)
	}
}

func TestRoute_GetEvents_missingQueryParams_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "events-noparam@ex.com")

	req := httptest.NewRequest(http.MethodGet, "/events", nil)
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

	req := httptest.NewRequest(http.MethodGet, eventsRangePath(now.Add(-time.Hour), now.Add(24*time.Hour)), nil)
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

	req := httptest.NewRequest(http.MethodGet, eventsRangePath(now.Add(-time.Hour), now.Add(24*time.Hour)), nil)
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

	req := httptest.NewRequest(http.MethodGet, "/events?startAt=2026-09-01T00:00:00Z&endAt=2026-10-01T00:00:00Z", nil)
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

func TestRoute_PutEvent_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	req := httptest.NewRequest(http.MethodPut, "/events/"+uuid.New().String(),
		strings.NewReader(`{"title":"x","startAt":"2026-09-01T00:00:00Z","endAt":"2026-09-01T01:00:00Z"}`))
	if code := responseCode(t, router, req); code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", code)
	}
}

func TestRoute_PutEvent_updatesOwnEvent_returns200(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "put-event-owner@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	now := time.Now().UTC().Truncate(time.Second)
	eventID := insertRouteTestEvent(t, userID, "Original title", now, now.Add(time.Hour))

	newStart := now.Add(2 * time.Hour)
	newEnd := now.Add(3 * time.Hour)
	bodyFmt := `{"title":"Updated title","description":"Updated desc",` +
		`"startAt":"%s","endAt":"%s","location":"Tokyo","url":"https://example.com"}`
	body := fmt.Sprintf(bodyFmt, newStart.Format(time.RFC3339), newEnd.Format(time.RFC3339))
	req := httptest.NewRequest(http.MethodPut, "/events/"+eventID, strings.NewReader(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Title    string `json:"title"`
		Location string `json:"location"`
		URL      string `json:"url"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Title != "Updated title" {
		t.Errorf("title mismatch: got %q", resp.Title)
	}
	if resp.Location != "Tokyo" {
		t.Errorf("location mismatch: got %q", resp.Location)
	}
}

func TestRoute_PutEvent_invalidDateRange_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "put-event-invalid@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	now := time.Now().UTC().Truncate(time.Second)
	eventID := insertRouteTestEvent(t, userID, "Original title", now, now.Add(time.Hour))

	body := fmt.Sprintf(
		`{"title":"Updated title","startAt":"%s","endAt":"%s"}`,
		now.Add(time.Hour).Format(time.RFC3339), now.Format(time.RFC3339),
	)
	req := httptest.NewRequest(http.MethodPut, "/events/"+eventID, strings.NewReader(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_PutEvent_nonExistentEvent_returns404(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "put-event-notfound@ex.com")

	body := `{"title":"x","startAt":"2026-09-01T00:00:00Z","endAt":"2026-09-01T01:00:00Z"}`
	req := httptest.NewRequest(http.MethodPut, "/events/"+uuid.New().String(), strings.NewReader(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_PutEvent_otherUsersEvent_returns404(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	ownerCookie := signupAndGetCookie(t, router, "put-event-owner2@ex.com")
	ownerID := getUserIDFromCookie(t, router, ownerCookie)
	otherCookie := signupAndGetCookie(t, router, "put-event-other@ex.com")

	now := time.Now().UTC().Truncate(time.Second)
	eventID := insertRouteTestEvent(t, ownerID, "Owner's event", now, now.Add(time.Hour))

	body := `{"title":"Hijacked","startAt":"2026-09-01T00:00:00Z","endAt":"2026-09-01T01:00:00Z"}`
	req := httptest.NewRequest(http.MethodPut, "/events/"+eventID, strings.NewReader(body))
	req.AddCookie(otherCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	// Ownership mismatches are reported as 404, the same as a missing event,
	// to avoid leaking event existence to non-owners.
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_PutEvent_pastEvent_canBeUpdated(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "put-event-past@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	past := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)
	eventID := insertRouteTestEvent(t, userID, "Past event", past, past.Add(time.Hour))

	body := fmt.Sprintf(
		`{"title":"Updated past event","startAt":"%s","endAt":"%s"}`,
		past.Format(time.RFC3339), past.Add(2*time.Hour).Format(time.RFC3339),
	)
	req := httptest.NewRequest(http.MethodPut, "/events/"+eventID, strings.NewReader(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func eventExistsInDB(t *testing.T, id string) bool {
	t.Helper()
	var exists bool
	err := routeTestPool.QueryRow(context.Background(),
		"SELECT EXISTS(SELECT 1 FROM events WHERE id = $1)", id,
	).Scan(&exists)
	if err != nil {
		t.Fatalf("check event existence: %v", err)
	}
	return exists
}

func TestRoute_DeleteEvent_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	req := httptest.NewRequest(http.MethodDelete, "/events/"+uuid.New().String(), nil)
	if code := responseCode(t, router, req); code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", code)
	}
}

func TestRoute_DeleteEvent_deletesOwnEvent_returns204(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "delete-event-owner@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	now := time.Now().UTC().Truncate(time.Second)
	eventID := insertRouteTestEvent(t, userID, "Original title", now, now.Add(time.Hour))

	req := httptest.NewRequest(http.MethodDelete, "/events/"+eventID, nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if eventExistsInDB(t, eventID) {
		t.Errorf("expected event %s to be deleted", eventID)
	}
}

func TestRoute_DeleteEvent_nonExistentEvent_returns404(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "delete-event-notfound@ex.com")

	req := httptest.NewRequest(http.MethodDelete, "/events/"+uuid.New().String(), nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_DeleteEvent_otherUsersEvent_returns404(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	ownerCookie := signupAndGetCookie(t, router, "delete-event-owner2@ex.com")
	ownerID := getUserIDFromCookie(t, router, ownerCookie)
	otherCookie := signupAndGetCookie(t, router, "delete-event-other@ex.com")

	now := time.Now().UTC().Truncate(time.Second)
	eventID := insertRouteTestEvent(t, ownerID, "Owner's event", now, now.Add(time.Hour))

	req := httptest.NewRequest(http.MethodDelete, "/events/"+eventID, nil)
	req.AddCookie(otherCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	// Ownership mismatches are reported as 404, the same as a missing event,
	// to avoid leaking event existence to non-owners (consistent with PUT).
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
	if !eventExistsInDB(t, eventID) {
		t.Errorf("expected event %s to remain after forbidden delete attempt", eventID)
	}
}

func TestRoute_DeleteEvent_pastEvent_canBeDeleted(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "delete-event-past@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	past := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)
	eventID := insertRouteTestEvent(t, userID, "Past event", past, past.Add(time.Hour))

	req := httptest.NewRequest(http.MethodDelete, "/events/"+eventID, nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
}

func getUserIDFromCookie(t *testing.T, router *chi.Mux, cookie *http.Cookie) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /auth/me: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode me response: %v", err)
	}
	return body.ID
}

func TestRoute_PostEvent_offsetDatetime_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "post-event-offset@ex.com")

	for _, startAt := range []string{"2026-11-01T09:00:00+09:00", "2026-11-01T00:00:00+00:00"} {
		t.Run(startAt, func(t *testing.T) {
			body := `{"title":"x","startAt":"` + startAt + `","endAt":testBodyEndAtUTC}`
			req := httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(body))
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestRoute_PostEvent_utcDatetime_returns201(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "post-event-utc@ex.com")

	tests := []struct{ startAt, endAt string }{
		{"2026-11-01T00:00:00Z", testBodyEndAtUTC},
		{"2026-11-01T00:00:00.000Z", "2026-11-01T01:00:00.000Z"},
	}
	for _, tt := range tests {
		t.Run(tt.startAt, func(t *testing.T) {
			body := `{"title":"x","startAt":"` + tt.startAt + `","endAt":"` + tt.endAt + `"}`
			req := httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(body))
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusCreated {
				t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestRoute_PutEvent_offsetDatetime_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "put-event-offset@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	now := time.Now().UTC().Truncate(time.Second)
	eventID := insertRouteTestEvent(t, userID, "Original title", now, now.Add(time.Hour))

	for _, endAt := range []string{"2026-11-01T10:00:00+09:00", "2026-11-01T01:00:00+00:00"} {
		t.Run(endAt, func(t *testing.T) {
			body := `{"title":"x","startAt":"2026-11-01T00:00:00Z","endAt":"` + endAt + `"}`
			req := httptest.NewRequest(http.MethodPut, "/events/"+eventID, strings.NewReader(body))
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestRoute_PutEvent_utcDatetimeWithMilliseconds_returns200(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "put-event-millis@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	now := time.Now().UTC().Truncate(time.Second)
	eventID := insertRouteTestEvent(t, userID, "Original title", now, now.Add(time.Hour))

	body := `{"title":"x","startAt":"2026-11-01T00:00:00.000Z","endAt":"2026-11-01T01:00:00.000Z"}`
	req := httptest.NewRequest(http.MethodPut, "/events/"+eventID, strings.NewReader(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestRoute_PostEvent_withRecurrence_Daily_Count3_returns201
// POST /events with a daily/count=3 recurrence → 201 with recurringSeries in
// the response body. GET /events covering that range returns all 3 occurrences.
func TestRoute_PostEvent_withRecurrence_Daily_Count3_returns201(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "recurrence-daily-count3@ex.com")

	start := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	body := fmt.Sprintf(`{
		"title": "Daily series",
		"startAt": "%s",
		"endAt":   "%s",
		"recurrence": {
			"pattern":  {"type": "daily"},
			"end":      {"type": "count", "count": 3},
			"timezone": "UTC"
		}
	}`, start.Format(time.RFC3339), end.Format(time.RFC3339))

	postReq := httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(body))
	postReq.AddCookie(cookie)
	postRec := httptest.NewRecorder()
	router.ServeHTTP(postRec, postReq)

	if postRec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", postRec.Code, postRec.Body.String())
	}

	var createResp struct {
		RecurringSeries *struct {
			ID  string `json:"id"`
			End struct {
				Type  string `json:"type"`
				Count *int   `json:"count"`
			} `json:"end"`
			Timezone string `json:"timezone"`
		} `json:"recurringSeries"`
	}
	if err := json.NewDecoder(postRec.Body).Decode(&createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if createResp.RecurringSeries == nil {
		t.Fatal("expected recurringSeries in response, got null")
	}
	if createResp.RecurringSeries.End.Type != "count" {
		t.Errorf("end.type mismatch: got %q", createResp.RecurringSeries.End.Type)
	}
	if createResp.RecurringSeries.End.Count == nil || *createResp.RecurringSeries.End.Count != 3 {
		t.Errorf("end.count mismatch: got %v", createResp.RecurringSeries.End.Count)
	}
	if createResp.RecurringSeries.Timezone != "UTC" {
		t.Errorf("timezone mismatch: got %q", createResp.RecurringSeries.Timezone)
	}

	// GET /events covering all 3 occurrences (day 1–3)
	rangeStart := start.Add(-time.Hour)
	rangeEnd := start.Add(3*24*time.Hour + time.Hour)
	getReq := httptest.NewRequest(http.MethodGet, eventsRangePath(rangeStart, rangeEnd), nil)
	getReq.AddCookie(cookie)
	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, getReq)

	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /events expected 200, got %d: %s", getRec.Code, getRec.Body.String())
	}
	var getResp struct {
		Events []struct {
			Title string `json:"title"`
		} `json:"events"`
	}
	if err := json.NewDecoder(getRec.Body).Decode(&getResp); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	if len(getResp.Events) != 3 {
		t.Fatalf("expected 3 occurrences, got %d: %+v", len(getResp.Events), getResp.Events)
	}
	for i, e := range getResp.Events {
		if e.Title != "Daily series" {
			t.Errorf("occurrence[%d] title mismatch: got %q", i, e.Title)
		}
	}
}

// TestRoute_PostEvent_withRecurrence_InvalidTimezone_returns400
// POST /events with an invalid timezone → 400 VALIDATION_ERROR.
// No events or series must be persisted.
func TestRoute_PostEvent_withRecurrence_InvalidTimezone_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "recurrence-bad-tz@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	start := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	body := fmt.Sprintf(`{
		"title": "Bad timezone",
		"startAt": "%s",
		"endAt":   "%s",
		"recurrence": {
			"pattern":  {"type": "daily"},
			"end":      {"type": "count", "count": 3},
			"timezone": "Invalid/Zone"
		}
	}`, start.Format(time.RFC3339), end.Format(time.RFC3339))

	req := httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var respBody struct {
		Code    string `json:"code"`
		Details []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"details"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&respBody); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if respBody.Code != codeValidationError {
		t.Errorf("code mismatch: got %q, want VALIDATION_ERROR", respBody.Code)
	}
	if len(respBody.Details) == 0 {
		t.Fatal("expected at least one validation detail")
	}
	if respBody.Details[0].Field != "recurrence.timezone" {
		t.Errorf("detail[0].field mismatch: got %q", respBody.Details[0].Field)
	}

	// No events must have been created: list in a wide range returns nothing.
	rangeStart := start.Add(-time.Hour)
	rangeEnd := start.Add(10 * 24 * time.Hour)
	getReq := httptest.NewRequest(http.MethodGet, eventsRangePath(rangeStart, rangeEnd), nil)
	getReq.AddCookie(cookie)
	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, getReq)

	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /events expected 200, got %d", getRec.Code)
	}
	var getResp struct {
		Events []any `json:"events"`
	}
	if err := json.NewDecoder(getRec.Body).Decode(&getResp); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	if len(getResp.Events) != 0 {
		t.Errorf("expected 0 events after failed recurrence, got %d (user=%s)", len(getResp.Events), userID)
	}
}
