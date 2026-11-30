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

	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/events/"+uuid.New().String(), nil)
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

	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/events/"+eventID, nil)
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

	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/events/"+uuid.New().String(), nil)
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

	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/events/"+eventID, nil)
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

	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/events/"+eventID, nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
}

func deleteEventWithScope(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, id, scope string,
) *httptest.ResponseRecorder {
	t.Helper()
	target := "/events/" + id
	if scope != "" {
		target += "?scope=" + scope
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, target, nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func requireNoContent(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /events/{id} expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
}

func requireScopeError(t *testing.T, rec *httptest.ResponseRecorder, code string) {
	t.Helper()
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"code":"`+code+`"`) || !strings.Contains(body, `"field":"scope"`) {
		t.Errorf("expected scope %s in details, got %s", code, body)
	}
}

func excludedDatesInDB(t *testing.T) []string {
	t.Helper()
	rows, err := routeTestPool.Query(context.Background(),
		"SELECT excluded_date::text FROM recurring_series_exceptions ORDER BY excluded_date")
	if err != nil {
		t.Fatalf("query excluded dates: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatalf("scan excluded date: %v", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read excluded dates: %v", err)
	}
	return out
}

// The series start 2027-01-04 10:00 in Asia/Tokyo, one occurrence a day.
var deleteScopeStart = time.Date(2027, 1, 4, 1, 0, 0, 0, time.UTC)

// eventsOfFirstDays returns the events in the first days of the series.
func eventsOfFirstDays(t *testing.T, router *chi.Mux, cookie *http.Cookie, days int) []routeTestEventWithSeries {
	t.Helper()
	return getEventsWithSeries(t, router, cookie, deleteScopeStart.Add(-time.Hour), deleteScopeStart.AddDate(0, 0, days))
}

func TestRoute_DeleteEvent_singleScope_excludesTheDate(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "delete-single@ex.com")
	before := postDailyCount5Series(t, router, cookie, deleteScopeStart)

	requireNoContent(t, deleteEventWithScope(t, router, cookie, before[2].ID, "single"))

	after := eventsOfFirstDays(t, router, cookie, 5)
	if len(after) != 4 {
		t.Fatalf("expected 4 occurrences, got %d", len(after))
	}
	for _, e := range after {
		if e.ID == before[2].ID {
			t.Errorf("expected occurrence %s to be deleted", e.ID)
		}
	}
	if got := excludedDatesInDB(t); len(got) != 1 || got[0] != "2027-01-06" {
		t.Errorf("excluded dates: got %v, want [2027-01-06]", got)
	}
	// "single" keeps the count, so the summary still shows 5 occurrences.
	if s := decodeSeries(t, after[0].RecurringSeries); s.End.Type != valCount || s.End.Count == nil || *s.End.Count != 5 {
		t.Errorf("end: got %+v, want count 5", s.End)
	}
}

func TestRoute_DeleteEvent_singleScope_lastOccurrence_deletesSeries(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "delete-single-last@ex.com")
	postDailyCount3Series(t, router, cookie, deleteScopeStart)

	for _, e := range eventsOfFirstDays(t, router, cookie, 3) {
		requireNoContent(t, deleteEventWithScope(t, router, cookie, e.ID, "single"))
	}

	if n := countRouteTestSeries(t); n != 0 {
		t.Errorf("expected the empty series to be deleted, got %d series", n)
	}
}

func TestRoute_DeleteEvent_futureScope_endsSeriesBeforeTheTarget(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "delete-future@ex.com")
	before := postDailyCount5Series(t, router, cookie, deleteScopeStart)
	// An excluded date after the target goes with the deleted occurrences.
	requireNoContent(t, deleteEventWithScope(t, router, cookie, before[3].ID, "single"))

	requireNoContent(t, deleteEventWithScope(t, router, cookie, before[2].ID, "future"))

	after := eventsOfFirstDays(t, router, cookie, 5)
	if len(after) != 2 || after[0].ID != before[0].ID || after[1].ID != before[1].ID {
		t.Fatalf("expected the first 2 occurrences to remain, got %+v", after)
	}
	var s struct {
		End struct {
			Type      string  `json:"type"`
			UntilDate *string `json:"untilDate"`
			Count     *int    `json:"count"`
		} `json:"end"`
	}
	if err := json.Unmarshal(after[0].RecurringSeries, &s); err != nil {
		t.Fatalf("decode recurringSeries: %v", err)
	}
	if s.End.Type != "until_date" || s.End.UntilDate == nil || *s.End.UntilDate != "2027-01-05" || s.End.Count != nil {
		t.Errorf("end: got %+v, want until_date 2027-01-05", s.End)
	}
	if got := excludedDatesInDB(t); len(got) != 0 {
		t.Errorf("excluded dates: got %v, want none", got)
	}
}

// "future" on the first occurrence leaves nothing, the same as "all".
func TestRoute_DeleteEvent_futureScope_firstOccurrence_deletesSeries(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "delete-future-first@ex.com")
	before := postDailyCount5Series(t, router, cookie, deleteScopeStart)

	requireNoContent(t, deleteEventWithScope(t, router, cookie, before[0].ID, "future"))

	if after := eventsOfFirstDays(t, router, cookie, 5); len(after) != 0 {
		t.Errorf("expected no occurrence, got %d", len(after))
	}
	if n := countRouteTestSeries(t); n != 0 {
		t.Errorf("expected the series to be deleted, got %d series", n)
	}
}

func TestRoute_DeleteEvent_allScope_deletesSeriesButKeepsDetachedEvent(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "delete-all@ex.com")
	before := postDailyCount5Series(t, router, cookie, deleteScopeStart)
	decodeEventWithSeries(t, putEventWithSeries(t, router, cookie, before[1].ID, before[1].StartAt, `, "scope": "single"`))

	requireNoContent(t, deleteEventWithScope(t, router, cookie, before[3].ID, "all"))

	after := eventsOfFirstDays(t, router, cookie, 5)
	if len(after) != 1 || after[0].ID != before[1].ID {
		t.Fatalf("expected only the detached event to remain, got %+v", after)
	}
	if n := countRouteTestSeries(t); n != 0 {
		t.Errorf("expected the series to be deleted, got %d series", n)
	}
	if got := excludedDatesInDB(t); len(got) != 0 {
		t.Errorf("excluded dates: got %v, want none", got)
	}
}

func TestRoute_DeleteEvent_occurrenceWithoutScope_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "delete-no-scope@ex.com")
	created := postDailyCount3Series(t, router, cookie, deleteScopeStart)

	requireScopeError(t, deleteEventWithScope(t, router, cookie, created.ID, ""), "REQUIRED")
	if !eventExistsInDB(t, created.ID) {
		t.Errorf("expected occurrence %s to remain", created.ID)
	}
}

func TestRoute_DeleteEvent_oneOffWithAllScope_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "delete-oneoff-all@ex.com")
	id := insertRouteTestEvent(t, getUserIDFromCookie(t, router, cookie), "One-off",
		deleteScopeStart, deleteScopeStart.Add(time.Hour))

	requireScopeError(t, deleteEventWithScope(t, router, cookie, id, "all"), "NOT_IN_SERIES")
	if !eventExistsInDB(t, id) {
		t.Errorf("expected event %s to remain", id)
	}
}

func TestRoute_DeleteEvent_invalidScope_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	cookie := signupAndGetCookie(t, router, "delete-invalid-scope@ex.com")
	id := insertRouteTestEvent(t, getUserIDFromCookie(t, router, cookie), "One-off",
		deleteScopeStart, deleteScopeStart.Add(time.Hour))

	requireScopeError(t, deleteEventWithScope(t, router, cookie, id, "weekly"), "INVALID_FORMAT")
}

func TestRoute_DeleteEvent_allScope_otherUsersOccurrence_returns404(t *testing.T) {
	setupRouteTest(t)
	router := buildEventTestRouter()
	ownerCookie := signupAndGetCookie(t, router, "delete-all-owner@ex.com")
	otherCookie := signupAndGetCookie(t, router, "delete-all-other@ex.com")
	before := postDailyCount3Series(t, router, ownerCookie, deleteScopeStart)

	rec := deleteEventWithScope(t, router, otherCookie, before.ID, "all")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
	if n := countRouteTestSeries(t); n != 1 {
		t.Errorf("expected the owner's series to remain, got %d series", n)
	}
}
