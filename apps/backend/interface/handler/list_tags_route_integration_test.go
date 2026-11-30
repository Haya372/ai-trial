//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func getTags(t *testing.T, router *chi.Mux, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/tags", nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRoute_ListTags_unauthenticated_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildTagTestRouter()

	rec := getTags(t, router, nil)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_ListTags_noTags_returnsEmptyArray(t *testing.T) {
	setupRouteTest(t)
	router := buildTagTestRouter()
	cookie := signupAndGetCookie(t, router, "tag-list-empty@ex.com")

	rec := getTags(t, router, cookie)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"tags":[]}` {
		t.Errorf("body: got %s, want {\"tags\":[]}", got)
	}
}

func TestRoute_ListTags_returnsOwnTagsInCreationOrderWithEventCount(t *testing.T) {
	setupRouteTest(t)
	router := buildTagTestRouter()
	cookie := signupAndGetCookie(t, router, "tag-list@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	otherCookie := signupAndGetCookie(t, router, "tag-list-other@ex.com")
	otherID := getUserIDFromCookie(t, router, otherCookie)

	now := time.Now().UTC()
	// Inserted newest first so that insertion order alone cannot pass.
	newer := insertRouteTestTag(t, userID, "Alpha", "blue", now)
	older := insertRouteTestTag(t, userID, "Beta", testTagColorRed, now.Add(-time.Hour))
	othersTag := insertRouteTestTag(t, otherID, "Other", testTagColorGreen, now.Add(-2*time.Hour))
	ev1 := insertRouteTestEvent(t, userID, "Meeting", now, now.Add(time.Hour))
	ev2 := insertRouteTestEvent(t, userID, "Lunch", now, now.Add(time.Hour))
	insertRouteTestEventTag(t, ev1, older, 1)
	insertRouteTestEventTag(t, ev2, older, 1)
	insertRouteTestEventTag(t, ev1, newer, 2)
	otherEv := insertRouteTestEvent(t, otherID, "Other", now, now.Add(time.Hour))
	insertRouteTestEventTag(t, otherEv, othersTag, 1)

	rec := getTags(t, router, cookie)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Tags []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Color      string `json:"color"`
			EventCount int    `json:"eventCount"`
		} `json:"tags"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	want := []struct {
		id, name, color string
		eventCount      int
	}{
		{older, "Beta", testTagColorRed, 2},
		{newer, "Alpha", "blue", 1},
	}
	if len(body.Tags) != len(want) {
		t.Fatalf("expected %d tags, got %d: %+v", len(want), len(body.Tags), body.Tags)
	}
	for i, w := range want {
		got := body.Tags[i]
		if got.ID != w.id || got.Name != w.name || got.Color != w.color || got.EventCount != w.eventCount {
			t.Errorf("tags[%d]: got %+v, want %+v", i, got, w)
		}
	}
}
