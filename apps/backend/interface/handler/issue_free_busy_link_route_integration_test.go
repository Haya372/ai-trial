//go:build integration

package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/securetoken"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
)

func postFreeBusyLink(t *testing.T, router *chi.Mux, cookie *http.Cookie, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/free-busy-links", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// issueFreeBusyLinkRouteBody covers every day of the week starting a week
// from today in UTC, so it stays valid whenever the test runs. A nil
// override removes the field.
func issueFreeBusyLinkRouteBody(t *testing.T, overrides map[string]any) (string, map[string]any) {
	t.Helper()
	start := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 7)
	end := start.AddDate(0, 0, 6)
	body := map[string]any{
		keyRecipientNote: "  " + testFreeBusyNote + "  ",
		keyStartDate:     start.Format(time.DateOnly),
		keyEndDate:       end.Format(time.DateOnly),
		keyWeekdays:      []int{1, 2, 3, 4, 5, 6, 7},
		keyStartMinute:   540,
		keyEndMinute:     1080,
		keyTimezone:      valUTC,
		keyExpiresAt:     end.AddDate(0, 0, 1).Format(time.RFC3339),
	}
	for k, v := range overrides {
		if v == nil {
			delete(body, k)
			continue
		}
		body[k] = v
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return string(b), body
}

func countFreeBusyLinks(t *testing.T) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(t.Context(), "SELECT COUNT(*) FROM free_busy_links").Scan(&n); err != nil {
		t.Fatalf("count free_busy_links: %v", err)
	}
	return n
}

func TestRoute_IssueFreeBusyLink_unauthenticated_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	body, _ := issueFreeBusyLinkRouteBody(t, nil)

	rec := postFreeBusyLink(t, router, nil, body)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
	if n := countFreeBusyLinks(t); n != 0 {
		t.Errorf("free_busy_links rows: got %d, want 0", n)
	}
}

func TestRoute_IssueFreeBusyLink_validBody_returns201AndStoresOnlyTheTokenHash(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-issue@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	body, sent := issueFreeBusyLinkRouteBody(t, nil)

	rec := postFreeBusyLink(t, router, cookie, body)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		ID            string `json:"id"`
		URL           string `json:"url"`
		RecipientNote string `json:"recipientNote"`
		StartDate     string `json:"startDate"`
		EndDate       string `json:"endDate"`
		Weekdays      []int  `json:"weekdays"`
		StartMinute   int    `json:"startMinute"`
		EndMinute     int    `json:"endMinute"`
		Timezone      string `json:"timezone"`
		ExpiresAt     string `json:"expiresAt"`
		CreatedAt     string `json:"createdAt"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	token, ok := strings.CutPrefix(resp.URL, "/free-busy/")
	if !ok || token == "" {
		t.Fatalf("url: got %q, want /free-busy/{token}", resp.URL)
	}
	if resp.RecipientNote != testFreeBusyNote {
		t.Errorf("recipientNote: got %q, want the trimmed %q", resp.RecipientNote, testFreeBusyNote)
	}
	if resp.StartDate != sent[keyStartDate] || resp.EndDate != sent[keyEndDate] ||
		!reflect.DeepEqual(resp.Weekdays, sent[keyWeekdays]) ||
		resp.StartMinute != 540 || resp.EndMinute != 1080 || resp.Timezone != valUTC ||
		resp.ExpiresAt != sent[keyExpiresAt] {
		t.Errorf("response does not echo the request: got %+v, sent %v", resp, sent)
	}

	var (
		storedUserID, tokenHash, note, startDate, endDate, timezone string
		mask, startMinute, endMinute                                int
		expiresAt, createdAt                                        time.Time
	)
	err := routeTestPool.QueryRow(t.Context(),
		`SELECT user_id, token_hash, recipient_note, start_date::text, end_date::text,
		        weekday_mask, start_minute, end_minute, timezone, expires_at, created_at
		 FROM free_busy_links WHERE id = $1`, resp.ID,
	).Scan(&storedUserID, &tokenHash, &note, &startDate, &endDate,
		&mask, &startMinute, &endMinute, &timezone, &expiresAt, &createdAt)
	if err != nil {
		t.Fatalf("select free_busy_links: %v", err)
	}
	if storedUserID != userID {
		t.Errorf("user_id: got %s, want %s", storedUserID, userID)
	}
	if tokenHash != securetoken.Hash(token) {
		t.Errorf("token_hash: got %q, want the SHA-256 of the returned token", tokenHash)
	}
	if note != testFreeBusyNote || startDate != sent[keyStartDate] || endDate != sent[keyEndDate] ||
		mask != 127 || startMinute != 540 || endMinute != 1080 || timezone != valUTC {
		t.Errorf("row: got note=%q %s-%s mask=%d %d-%d %s",
			note, startDate, endDate, mask, startMinute, endMinute, timezone)
	}
	if got := expiresAt.UTC().Format(time.RFC3339); got != sent[keyExpiresAt] {
		t.Errorf("expires_at: got %s, want %s", got, sent[keyExpiresAt])
	}
	if got := createdAt.UTC().Format(time.RFC3339Nano); got != resp.CreatedAt {
		t.Errorf("created_at: got %s, want the response's createdAt %s", got, resp.CreatedAt)
	}
	if d := time.Since(createdAt); d < 0 || d > time.Minute {
		t.Errorf("created_at: got %s, want about now", createdAt)
	}
}

func TestRoute_IssueFreeBusyLink_outOfRangeValues_returns400WithEveryDetailAndStoresNothing(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-issue-invalid@ex.com")
	body, _ := issueFreeBusyLinkRouteBody(t, map[string]any{
		keyRecipientNote: strings.Repeat("あ", 51),
		keyWeekdays:      []int{},
		keyTimezone:      "Local",
	})

	rec := postFreeBusyLink(t, router, cookie, body)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Code    string `json:"code"`
		Details []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"details"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	got := make([]string, len(resp.Details))
	for i, d := range resp.Details {
		got[i] = d.Field + "/" + d.Code
	}
	want := []string{"recipientNote/NOTE_TOO_LONG", "timezone/INVALID_TIMEZONE", "weekdays/NO_WEEKDAY_SELECTED"}
	if resp.Code != codeValidationError || !reflect.DeepEqual(got, want) {
		t.Errorf("body: got %s %v, want %s %v", resp.Code, got, codeValidationError, want)
	}
	if n := countFreeBusyLinks(t); n != 0 {
		t.Errorf("free_busy_links rows: got %d, want 0", n)
	}
}

func TestRoute_IssueFreeBusyLink_missingField_returns400WithEmptyDetails(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-issue-missing@ex.com")
	body, _ := issueFreeBusyLinkRouteBody(t, map[string]any{keyTimezone: nil})

	rec := postFreeBusyLink(t, router, cookie, body)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["code"] != codeValidationError {
		t.Errorf("code: got %v, want %s", resp["code"], codeValidationError)
	}
	if !reflect.DeepEqual(resp["details"], []any{}) {
		t.Errorf("details: got %v, want []", resp["details"])
	}
	if n := countFreeBusyLinks(t); n != 0 {
		t.Errorf("free_busy_links rows: got %d, want 0", n)
	}
}

func TestRoute_IssueFreeBusyLink_issuedLinkIsListedOnlyForTheIssuer(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-issue-own@ex.com")
	otherCookie := signupAndGetCookie(t, router, "fbl-issue-other@ex.com")
	body, _ := issueFreeBusyLinkRouteBody(t, nil)

	rec := postFreeBusyLink(t, router, cookie, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var issued struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&issued); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	for _, tc := range []struct {
		name   string
		cookie *http.Cookie
		want   []string
	}{
		{name: "issuer", cookie: cookie, want: []string{issued.ID}},
		{name: "other user", cookie: otherCookie, want: []string{}},
	} {
		list := getFreeBusyLinks(t, router, tc.cookie)
		var resp struct {
			Links []struct {
				ID string `json:"id"`
			} `json:"links"`
		}
		if err := json.NewDecoder(list.Body).Decode(&resp); err != nil {
			t.Fatalf("%s: decode list: %v", tc.name, err)
		}
		got := make([]string, len(resp.Links))
		for i, l := range resp.Links {
			got[i] = l.ID
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: listed ids: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A weekdays array past the body limit is rejected before it is decoded
// (ADR-054), so no link is stored.
func TestRoute_IssueFreeBusyLink_bodyOverLimit_returns413(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-body-limit@example.com")
	weekdays := make([]int, mw.MaxRequestBodyBytes/2)
	for i := range weekdays {
		weekdays[i] = 1
	}
	body, _ := issueFreeBusyLinkRouteBody(t, map[string]any{keyWeekdays: weekdays})

	rec := postFreeBusyLink(t, router, cookie, body)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if resp["code"] != "PAYLOAD_TOO_LARGE" {
		t.Errorf("code = %v, want PAYLOAD_TOO_LARGE", resp["code"])
	}
	if n := countFreeBusyLinks(t); n != 0 {
		t.Errorf("free_busy_links rows = %d, want 0", n)
	}
}
