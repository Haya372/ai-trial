//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

type searchEventsRouteBody struct {
	Events []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Tags  []struct {
			Name string `json:"name"`
		} `json:"tags"`
	} `json:"events"`
	HasMore bool `json:"hasMore"`
}

func searchEventsPath(q string, todayStartAt time.Time) string {
	v := url.Values{}
	v.Set("q", q)
	v.Set("todayStartAt", todayStartAt.UTC().Format(time.RFC3339))
	return "/events/search?" + v.Encode()
}

func doSearchEvents(t *testing.T, router *chi.Mux, cookie *http.Cookie, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRoute_SearchEvents_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	rec := doSearchEvents(t, router, nil, searchEventsPath("sync", time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)))

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

// タイトル一致とタグ名一致の両方が、今後の予定→過去の予定の順で返ることを確認する。
func TestRoute_SearchEvents_matchesTitleAndTag_returns200(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "search-events-match@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	todayStartAt := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	past := todayStartAt.Add(-48 * time.Hour)
	future := todayStartAt.Add(24 * time.Hour)
	insertRouteTestEvent(t, userID, "Weekly Meeting", past, past.Add(time.Hour))
	tagged := insertRouteTestEvent(t, userID, "1on1", future, future.Add(time.Hour))
	tagID := insertRouteTestTag(t, userID, "meeting slot", "blue", todayStartAt)
	insertRouteTestEventTag(t, tagged, tagID, 0)
	insertRouteTestEvent(t, userID, "Lunch", future, future.Add(time.Hour))

	rec := doSearchEvents(t, router, cookie, searchEventsPath("  MEETING  ", todayStartAt))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body searchEventsRouteBody
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.HasMore {
		t.Error("expected hasMore to be false")
	}
	if len(body.Events) != 2 {
		t.Fatalf("expected 2 events, got %+v", body.Events)
	}
	if body.Events[0].Title != "1on1" || body.Events[1].Title != "Weekly Meeting" {
		t.Errorf("order mismatch: got %q, %q", body.Events[0].Title, body.Events[1].Title)
	}
	if len(body.Events[0].Tags) != 1 || body.Events[0].Tags[0].Name != "meeting slot" {
		t.Errorf("tags mismatch: got %+v", body.Events[0].Tags)
	}
}

func TestRoute_SearchEvents_excludesOtherUsersEvents(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()

	cookie := signupAndGetCookie(t, router, "search-events-me@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	otherCookie := signupAndGetCookie(t, router, "search-events-other@ex.com")
	otherID := getUserIDFromCookie(t, router, otherCookie)

	todayStartAt := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	start := todayStartAt.Add(time.Hour)
	insertRouteTestEvent(t, userID, "My sync", start, start.Add(time.Hour))
	insertRouteTestEvent(t, otherID, "Their sync", start, start.Add(time.Hour))

	rec := doSearchEvents(t, router, cookie, searchEventsPath("sync", todayStartAt))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body searchEventsRouteBody
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Events) != 1 || body.Events[0].Title != "My sync" {
		t.Errorf("expected only own event, got %+v", body.Events)
	}
}

func TestRoute_SearchEvents_invalidQuery_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "search-events-invalid@ex.com")

	tests := []struct {
		name string
		path string
	}{
		{"blank q", "/events/search?q=%20&todayStartAt=2026-12-06T15:00:00Z"},
		{"offset todayStartAt", "/events/search?q=x&todayStartAt=2026-12-07T00:00:00%2B09:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doSearchEvents(t, router, cookie, tt.path)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}
