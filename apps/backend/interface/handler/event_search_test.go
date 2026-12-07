package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	eventuc "github.com/Haya372/ai-trial/backend/usecase/event"
)

const (
	testSearchTodayStartAt = "2026-12-06T15:00:00Z"
	testSearchFieldQ       = "q"
	testSearchFieldToday   = "todayStartAt"
)

type stubSearchEventsExec struct {
	fn func(context.Context, uuid.UUID, eventuc.SearchEventsInput) (eventuc.SearchResult, error)
}

func (s *stubSearchEventsExec) Execute(
	ctx context.Context, userID uuid.UUID, in eventuc.SearchEventsInput,
) (eventuc.SearchResult, error) {
	if s.fn == nil {
		return eventuc.SearchResult{}, nil
	}
	return s.fn(ctx, userID, in)
}

// searchEventsRequest omits a parameter whose value is nil, so tests can
// distinguish a missing parameter from an empty one.
func searchEventsRequest(t *testing.T, q, todayStartAt *string) *http.Request {
	t.Helper()
	v := url.Values{}
	if q != nil {
		v.Set(testSearchFieldQ, *q)
	}
	if todayStartAt != nil {
		v.Set(testSearchFieldToday, *todayStartAt)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "/events/search?"+v.Encode(), nil)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	return req
}

func searchEventsRequestAsUser(t *testing.T, userID uuid.UUID, q, todayStartAt *string) *http.Request {
	t.Helper()
	req := searchEventsRequest(t, q, todayStartAt)
	u := newStubUser(userID, "user@example.com", "User")
	return req.WithContext(context.WithValue(req.Context(), ctxkey.User, u))
}

type searchErrorBody struct {
	Code    string `json:"code"`
	Details []struct {
		Field string `json:"field"`
		Code  string `json:"code"`
	} `json:"details"`
}

func decodeSearchError(t *testing.T, w *httptest.ResponseRecorder) searchErrorBody {
	t.Helper()
	var body searchErrorBody
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return body
}

func TestEventSearchHandler_SearchEvents_PassesTrimmedKeywordAndTodayStartAt(t *testing.T) {
	userID := uuid.New()
	var gotUserID uuid.UUID
	var gotIn eventuc.SearchEventsInput
	stub := &stubSearchEventsExec{
		fn: func(_ context.Context, uid uuid.UUID, in eventuc.SearchEventsInput) (eventuc.SearchResult, error) {
			gotUserID = uid
			gotIn = in
			return eventuc.SearchResult{}, nil
		},
	}
	h := handler.NewEventSearchHandler(stub, testLogger)

	w := httptest.NewRecorder()
	// U+3000 (ideographic space) is what a Japanese IME types, so it must be trimmed too.
	h.SearchEvents(w, searchEventsRequestAsUser(t, userID, new(" \u3000weekly sync\t"), new(testSearchTodayStartAt)))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if gotUserID != userID {
		t.Errorf("userID mismatch: got %v, want %v", gotUserID, userID)
	}
	if gotIn.Keyword != "weekly sync" {
		t.Errorf("keyword mismatch: got %q, want %q", gotIn.Keyword, "weekly sync")
	}
	if want := mustParseTime(t, testSearchTodayStartAt); !gotIn.TodayStartAt.Equal(want) {
		t.Errorf("todayStartAt mismatch: got %v, want %v", gotIn.TodayStartAt, want)
	}
}

func TestEventSearchHandler_SearchEvents_ReturnsEventsAndHasMore(t *testing.T) {
	eventID := uuid.New()
	tagID := uuid.New()
	subID := uuid.New()
	subEventID := uuid.New()
	seriesID := uuid.New()
	start := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	stub := &stubSearchEventsExec{
		fn: func(context.Context, uuid.UUID, eventuc.SearchEventsInput) (eventuc.SearchResult, error) {
			return eventuc.SearchResult{
				Events: []eventuc.EventReadModel{
					{
						ID: eventID, Title: "Weekly sync", StartAt: start, EndAt: start.Add(time.Hour),
						Location: testEventLocation,
						Tags:     []eventuc.EventTagReadModel{{ID: tagID, Name: testTagName, Color: testEventTagColor}},
						RecurringSeries: &eventuc.RecurringSeriesReadModel{
							ID: seriesID, PatternType: "weekly", EndType: "never", Timezone: "Asia/Tokyo",
						},
					},
					{
						ID: subEventID, Title: "Shared sync", StartAt: start, EndAt: start.Add(time.Hour),
						IsSubscribed: true, SubscriptionID: &subID, Tags: []eventuc.EventTagReadModel{},
					},
				},
				HasMore: true,
			}, nil
		},
	}
	h := handler.NewEventSearchHandler(stub, testLogger)

	w := httptest.NewRecorder()
	h.SearchEvents(w, searchEventsRequestAsUser(t, uuid.New(), new("sync"), new(testSearchTodayStartAt)))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != contentTypeJSON {
		t.Errorf("content-type mismatch: got %q", ct)
	}
	var body struct {
		Events []struct {
			ID             uuid.UUID  `json:"id"`
			Title          string     `json:"title"`
			Location       *string    `json:"location"`
			IsSubscribed   bool       `json:"isSubscribed"`
			SubscriptionID *uuid.UUID `json:"subscriptionId"`
			Tags           []struct {
				ID uuid.UUID `json:"id"`
			} `json:"tags"`
			RecurringSeries *struct {
				ID uuid.UUID `json:"id"`
			} `json:"recurringSeries"`
		} `json:"events"`
		HasMore bool `json:"hasMore"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !body.HasMore {
		t.Error("expected hasMore to be true")
	}
	if len(body.Events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(body.Events))
	}
	own, sub := body.Events[0], body.Events[1]
	if own.ID != eventID || own.Title != "Weekly sync" {
		t.Errorf("own event mismatch: got %+v", own)
	}
	if own.Location == nil || *own.Location != testEventLocation {
		t.Errorf("location mismatch: got %v", own.Location)
	}
	if len(own.Tags) != 1 || own.Tags[0].ID != tagID {
		t.Errorf("tags mismatch: got %+v", own.Tags)
	}
	if own.RecurringSeries == nil || own.RecurringSeries.ID != seriesID {
		t.Errorf("recurringSeries mismatch: got %+v", own.RecurringSeries)
	}
	if !sub.IsSubscribed || sub.SubscriptionID == nil || *sub.SubscriptionID != subID {
		t.Errorf("subscribed event mismatch: got %+v", sub)
	}
	if sub.Tags == nil || len(sub.Tags) != 0 {
		t.Errorf("expected subscribed event tags to be an empty array, got %+v", sub.Tags)
	}
	if sub.RecurringSeries != nil {
		t.Errorf("expected subscribed event recurringSeries to be null, got %+v", sub.RecurringSeries)
	}
}

func TestEventSearchHandler_SearchEvents_NoMatch_ReturnsEmptyArray(t *testing.T) {
	h := handler.NewEventSearchHandler(&stubSearchEventsExec{}, testLogger)

	w := httptest.NewRecorder()
	h.SearchEvents(w, searchEventsRequestAsUser(t, uuid.New(), new("none"), new(testSearchTodayStartAt)))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if got := strings.TrimSpace(w.Body.String()); got != `{"events":[],"hasMore":false}` {
		t.Errorf("body mismatch: got %s", got)
	}
}

func TestEventSearchHandler_SearchEvents_KeywordLength(t *testing.T) {
	cases := []struct {
		name     string
		q        string
		wantCode int
	}{
		// Code points, not bytes: 100 three-byte characters are still 100.
		{name: "100 code points", q: strings.Repeat("あ", 100), wantCode: http.StatusOK},
		{name: "100 code points with surrounding spaces", q: "  " + strings.Repeat("a", 100) + "  ", wantCode: http.StatusOK},
		{name: "101 code points", q: strings.Repeat("あ", 101), wantCode: http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := handler.NewEventSearchHandler(&stubSearchEventsExec{}, testLogger)

			w := httptest.NewRecorder()
			h.SearchEvents(w, searchEventsRequestAsUser(t, uuid.New(), new(c.q), new(testSearchTodayStartAt)))

			if w.Code != c.wantCode {
				t.Fatalf("expected %d, got %d: %s", c.wantCode, w.Code, w.Body.String())
			}
			if c.wantCode != http.StatusBadRequest {
				return
			}
			body := decodeSearchError(t, w)
			if body.Code != codeValidationError {
				t.Errorf("code mismatch: got %q", body.Code)
			}
			if len(body.Details) != 1 || body.Details[0].Field != testSearchFieldQ || body.Details[0].Code != "TOO_LONG" {
				t.Errorf("details mismatch: got %+v", body.Details)
			}
		})
	}
}

func TestEventSearchHandler_SearchEvents_KeywordRequired(t *testing.T) {
	cases := []struct {
		name string
		q    *string
	}{
		{name: "missing", q: nil},
		{name: "empty", q: new("")},
		{name: "whitespace only", q: new(" 　\t")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			called := false
			stub := &stubSearchEventsExec{
				fn: func(context.Context, uuid.UUID, eventuc.SearchEventsInput) (eventuc.SearchResult, error) {
					called = true
					return eventuc.SearchResult{}, nil
				},
			}
			h := handler.NewEventSearchHandler(stub, testLogger)

			w := httptest.NewRecorder()
			h.SearchEvents(w, searchEventsRequestAsUser(t, uuid.New(), c.q, new(testSearchTodayStartAt)))

			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d", w.Code)
			}
			if called {
				t.Error("usecase must not be called")
			}
			body := decodeSearchError(t, w)
			if body.Code != codeValidationError {
				t.Errorf("code mismatch: got %q", body.Code)
			}
			if len(body.Details) != 1 || body.Details[0].Field != testSearchFieldQ || body.Details[0].Code != codeRequired {
				t.Errorf("details mismatch: got %+v", body.Details)
			}
		})
	}
}

// PostgreSQL rejects these bytes in a text parameter, so they must stop here
// as a 400 instead of surfacing as a 500 from the query.
func TestEventSearchHandler_SearchEvents_KeywordInvalidBytes(t *testing.T) {
	cases := []struct {
		name string
		q    string
	}{
		{name: "invalid UTF-8", q: "a\xffb"},
		{name: "NUL", q: "a\x00b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			called := false
			stub := &stubSearchEventsExec{
				fn: func(context.Context, uuid.UUID, eventuc.SearchEventsInput) (eventuc.SearchResult, error) {
					called = true
					return eventuc.SearchResult{}, nil
				},
			}
			h := handler.NewEventSearchHandler(stub, testLogger)

			w := httptest.NewRecorder()
			h.SearchEvents(w, searchEventsRequestAsUser(t, uuid.New(), new(c.q), new(testSearchTodayStartAt)))

			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d", w.Code)
			}
			if called {
				t.Error("usecase must not be called")
			}
			body := decodeSearchError(t, w)
			if body.Code != codeValidationError {
				t.Errorf("code mismatch: got %q", body.Code)
			}
			if len(body.Details) != 1 || body.Details[0].Field != testSearchFieldQ ||
				body.Details[0].Code != "INVALID_FORMAT" {
				t.Errorf("details mismatch: got %+v", body.Details)
			}
		})
	}
}

func TestEventSearchHandler_SearchEvents_InvalidTodayStartAt(t *testing.T) {
	cases := []struct {
		name  string
		value *string
	}{
		{name: "missing", value: nil},
		{name: "not RFC 3339", value: new("2026-12-06")},
		{name: testCaseZeroOffset, value: new("2026-12-06T15:00:00+00:00")},
		{name: "non-UTC offset", value: new("2026-12-07T00:00:00+09:00")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			called := false
			stub := &stubSearchEventsExec{
				fn: func(context.Context, uuid.UUID, eventuc.SearchEventsInput) (eventuc.SearchResult, error) {
					called = true
					return eventuc.SearchResult{}, nil
				},
			}
			h := handler.NewEventSearchHandler(stub, testLogger)

			w := httptest.NewRecorder()
			h.SearchEvents(w, searchEventsRequestAsUser(t, uuid.New(), new("sync"), c.value))

			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d", w.Code)
			}
			if called {
				t.Error("usecase must not be called")
			}
			body := decodeSearchError(t, w)
			if body.Code != codeValidationError {
				t.Errorf("code mismatch: got %q", body.Code)
			}
			if len(body.Details) != 1 || body.Details[0].Field != testSearchFieldToday {
				t.Errorf("details mismatch: got %+v", body.Details)
			}
		})
	}
}

func TestEventSearchHandler_SearchEvents_Unauthorized(t *testing.T) {
	h := handler.NewEventSearchHandler(&stubSearchEventsExec{}, testLogger)

	w := httptest.NewRecorder()
	h.SearchEvents(w, searchEventsRequest(t, new("sync"), new(testSearchTodayStartAt)))

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestEventSearchHandler_SearchEvents_InternalError(t *testing.T) {
	stub := &stubSearchEventsExec{
		fn: func(context.Context, uuid.UUID, eventuc.SearchEventsInput) (eventuc.SearchResult, error) {
			return eventuc.SearchResult{}, errInternal
		},
	}
	h := handler.NewEventSearchHandler(stub, testLogger)

	w := httptest.NewRecorder()
	h.SearchEvents(w, searchEventsRequestAsUser(t, uuid.New(), new("sync"), new(testSearchTodayStartAt)))

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected 500, got %d", w.Code)
	}
	if body := decodeSearchError(t, w); body.Code != codeInternalError {
		t.Errorf("code mismatch: got %q", body.Code)
	}
}
