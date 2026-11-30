//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func putTag(t *testing.T, router *chi.Mux, cookie *http.Cookie, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/tags/"+id, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func tagRow(t *testing.T, id string) (string, string) {
	t.Helper()
	var name, color string
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT name, color FROM tags WHERE id = $1", id,
	).Scan(&name, &color); err != nil {
		t.Fatalf("select tag: %v", err)
	}
	return name, color
}

func TestRoute_UpdateTag_unauthenticated_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildTagTestRouter()

	rec := putTag(t, router, nil, uuid.NewString(), `{"name":"work","color":"red"}`)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_UpdateTag_success_returns200WithEventCountAndStoresChanges(t *testing.T) {
	setupRouteTest(t)
	router := buildTagTestRouter()
	cookie := signupAndGetCookie(t, router, "tag-update@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)

	now := time.Now().UTC()
	tagID := insertRouteTestTag(t, userID, "Work", testTagColorRed, now)
	ev1 := insertRouteTestEvent(t, userID, "Meeting", now, now.Add(time.Hour))
	ev2 := insertRouteTestEvent(t, userID, "Lunch", now, now.Add(time.Hour))
	insertRouteTestEventTag(t, ev1, tagID, 1)
	insertRouteTestEventTag(t, ev2, tagID, 1)

	rec := putTag(t, router, cookie, tagID, `{"name":"  Office  ","color":"indigo"}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Color      string `json:"color"`
		EventCount *int   `json:"eventCount"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.ID != tagID || body.Name != "Office" || body.Color != routeTestTagIndigo {
		t.Errorf("body: got %+v", body)
	}
	if body.EventCount == nil || *body.EventCount != 2 {
		t.Errorf("eventCount: got %v, want 2", body.EventCount)
	}
	if name, color := tagRow(t, tagID); name != "Office" || color != routeTestTagIndigo {
		t.Errorf("stored tag: got %s/%s, want Office/indigo", name, color)
	}
}

func TestRoute_UpdateTag_ownNameWithDifferentCase_returns200(t *testing.T) {
	setupRouteTest(t)
	router := buildTagTestRouter()
	cookie := signupAndGetCookie(t, router, "tag-update-case@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	tagID := insertRouteTestTag(t, userID, "work", testTagColorRed, time.Now().UTC())

	rec := putTag(t, router, cookie, tagID, `{"name":"WORK","color":"red"}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if name, _ := tagRow(t, tagID); name != "WORK" {
		t.Errorf("stored name: got %s, want WORK", name)
	}
}

func TestRoute_UpdateTag_nameOfAnotherOwnTag_returns409(t *testing.T) {
	setupRouteTest(t)
	router := buildTagTestRouter()
	cookie := signupAndGetCookie(t, router, "tag-update-conflict@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	now := time.Now().UTC()
	insertRouteTestTag(t, userID, "Work", testTagColorRed, now)
	tagID := insertRouteTestTag(t, userID, testTagPrivate, "blue", now)

	rec := putTag(t, router, cookie, tagID, `{"name":"WORK","color":"blue"}`)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
	if code, _ := decodeErrorBody(t, rec); code != codeTagNameTaken {
		t.Errorf("code: got %q, want TAG_NAME_TAKEN", code)
	}
	if name, _ := tagRow(t, tagID); name != testTagPrivate {
		t.Errorf("stored name: got %s, want it unchanged as Private", name)
	}
}

func TestRoute_UpdateTag_notOwnedOrMissing_returns404(t *testing.T) {
	setupRouteTest(t)
	router := buildTagTestRouter()
	cookie := signupAndGetCookie(t, router, "tag-update-404@ex.com")
	otherCookie := signupAndGetCookie(t, router, "tag-update-404-other@ex.com")
	otherID := getUserIDFromCookie(t, router, otherCookie)
	othersTag := insertRouteTestTag(t, otherID, "Other", testTagColorGreen, time.Now().UTC())

	for name, id := range map[string]string{"another user's tag": othersTag, "missing tag": uuid.NewString()} {
		t.Run(name, func(t *testing.T) {
			rec := putTag(t, router, cookie, id, `{"name":"Mine","color":"red"}`)

			if rec.Code != http.StatusNotFound {
				t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
	if name, color := tagRow(t, othersTag); name != "Other" || color != testTagColorGreen {
		t.Errorf("another user's tag: got %s/%s, want it unchanged", name, color)
	}
}

func TestRoute_UpdateTag_invalidID_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildTagTestRouter()
	cookie := signupAndGetCookie(t, router, "tag-update-400@ex.com")

	rec := putTag(t, router, cookie, "not-a-uuid", `{"name":"work","color":"red"}`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}
