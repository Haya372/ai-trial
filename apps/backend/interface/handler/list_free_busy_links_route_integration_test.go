//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func getFreeBusyLinks(t *testing.T, router *chi.Mux, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/free-busy-links", nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRoute_ListFreeBusyLinks_unauthenticated_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()

	rec := getFreeBusyLinks(t, router, nil)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_ListFreeBusyLinks_noLinks_returnsEmptyArray(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-list-empty@ex.com")

	rec := getFreeBusyLinks(t, router, cookie)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"links":[]}` {
		t.Errorf("body: got %s, want {\"links\":[]}", got)
	}
}

func TestRoute_ListFreeBusyLinks_returnsOwnUnexpiredLinksNewestFirst(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-list@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	otherCookie := signupAndGetCookie(t, router, "fbl-list-other@ex.com")
	otherID := getUserIDFromCookie(t, router, otherCookie)

	now := time.Now().UTC().Truncate(time.Second)
	// Inserted oldest first so that insertion order alone cannot pass.
	older := insertFreeBusyLinksTestLink(t, userID, "hash-older", "", now.Add(time.Hour), now.Add(-2*time.Hour))
	newer := insertFreeBusyLinksTestLink(
		t, userID, "hash-newer", testFreeBusyNote, now.Add(24*time.Hour), now.Add(-time.Hour),
	)
	insertFreeBusyLinksTestLink(t, userID, "hash-expired", "expired", now.Add(-time.Minute), now.Add(-3*time.Hour))
	insertFreeBusyLinksTestLink(t, otherID, "hash-other", "other", now.Add(time.Hour), now.Add(-30*time.Minute))

	rec := getFreeBusyLinks(t, router, cookie)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Links []map[string]any `json:"links"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Links) != 2 {
		t.Fatalf("links: got %d, want 2: %v", len(body.Links), body.Links)
	}
	if body.Links[0]["id"] != newer || body.Links[1]["id"] != older {
		t.Fatalf("ids: got [%v %v], want [%s %s]", body.Links[0]["id"], body.Links[1]["id"], newer, older)
	}
	// The full field set also shows that no token or URL is returned (SPEC-015).
	want := map[string]any{
		"id":            newer,
		"recipientNote": testFreeBusyNote,
		"startDate":     "2027-01-04",
		"endDate":       "2027-02-28",
		"weekdays":      []any{1.0, 3.0, 5.0},
		"startMinute":   540.0,
		"endMinute":     1080.0,
		"timezone":      valAsiaTokyoTZ,
		"expiresAt":     now.Add(24 * time.Hour).Format(time.RFC3339),
		"createdAt":     now.Add(-time.Hour).Format(time.RFC3339),
	}
	if !reflect.DeepEqual(body.Links[0], want) {
		t.Errorf("links[0]:\n got %v\nwant %v", body.Links[0], want)
	}
}
