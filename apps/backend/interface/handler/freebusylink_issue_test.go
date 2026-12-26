package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
)

// Request body keys of POST /free-busy-links.
const (
	keyRecipientNote = "recipientNote"
	keyStartDate     = "startDate"
	keyEndDate       = "endDate"
	keyWeekdays      = "weekdays"
	keyStartMinute   = "startMinute"
	keyEndMinute     = "endMinute"
	keyExpiresAt     = "expiresAt"
)

type issueFreeBusyLinkFunc func(
	ctx context.Context, userID uuid.UUID, in freebusylinkuc.IssueLinkInput,
) (*freebusylinkuc.IssueLinkResult, error)

type stubIssueFreeBusyLinkExec struct {
	called bool
	fn     issueFreeBusyLinkFunc
}

func (s *stubIssueFreeBusyLinkExec) Execute(
	ctx context.Context, userID uuid.UUID, in freebusylinkuc.IssueLinkInput,
) (*freebusylinkuc.IssueLinkResult, error) {
	s.called = true
	return s.fn(ctx, userID, in)
}

func newIssueFreeBusyLinkHandler(stub *stubIssueFreeBusyLinkExec, logger *slog.Logger) *handler.FreeBusyLinkHandler {
	return handler.NewFreeBusyLinkHandler(&stubListFreeBusyLinksExec{}, &stubDeleteFreeBusyLinkExec{}, stub, logger)
}

func issueFreeBusyLinkRequest(t *testing.T, body string, userID *uuid.UUID) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(
		context.Background(), http.MethodPost, "/free-busy-links", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if userID != nil {
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.User, newStubUser(*userID, "u@ex.com", "U")))
	}
	return req
}

// issueFreeBusyLinkBody returns a valid request body with fields replaced by
// overrides; a nil override removes the field.
func issueFreeBusyLinkBody(t *testing.T, overrides map[string]any) string {
	t.Helper()
	body := map[string]any{
		keyRecipientNote: testFreeBusyNote,
		keyStartDate:     "2026-12-28",
		keyEndDate:       "2027-01-03",
		keyWeekdays:      []int{1, 2, 3, 4, 5},
		keyStartMinute:   540,
		keyEndMinute:     1080,
		keyTimezone:      valAsiaTokyoTZ,
		keyExpiresAt:     "2027-01-03T15:00:00Z",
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
	return string(b)
}

type issueErrorBody struct {
	Code    string `json:"code"`
	Details []struct {
		Field   string `json:"field"`
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"details"`
}

func decodeIssueErrorBody(t *testing.T, w *httptest.ResponseRecorder) issueErrorBody {
	t.Helper()
	var body issueErrorBody
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return body
}

func TestFreeBusyLinkHandler_IssueFreeBusyLink_Success_Returns201WithURL(t *testing.T) {
	userID := uuid.New()
	linkID := uuid.New()
	jst := time.FixedZone("JST", 9*60*60)
	var got freebusylinkuc.IssueLinkInput
	stub := &stubIssueFreeBusyLinkExec{
		fn: func(
			_ context.Context, uid uuid.UUID, in freebusylinkuc.IssueLinkInput,
		) (*freebusylinkuc.IssueLinkResult, error) {
			if uid != userID {
				t.Errorf("userID: got %v, want %v", uid, userID)
			}
			got = in
			link, err := freebusylink.Restore(freebusylink.RestoreParams{
				ID: linkID, UserID: uid, TokenHash: freebusylink.NewTokenHash("hash"),
				RecipientNote: testFreeBusyNote,
				StartDate:     mustFreeBusyDate(t, 2026, time.December, 28),
				EndDate:       mustFreeBusyDate(t, 2027, time.January, 3),
				WeekdayMask:   0b11111, StartMinute: 540, EndMinute: 1080, Timezone: valAsiaTokyoTZ,
				// Non-UTC times check that the response is converted to UTC (ADR-036).
				ExpiresAt: time.Date(2027, time.January, 4, 0, 0, 0, 0, jst),
				CreatedAt: time.Date(2026, time.December, 25, 21, 0, 0, 0, jst),
			})
			if err != nil {
				t.Fatalf("Restore: %v", err)
			}
			return &freebusylinkuc.IssueLinkResult{Link: link, Token: freebusylink.NewToken("plain-token")}, nil
		},
	}
	w := httptest.NewRecorder()

	newIssueFreeBusyLinkHandler(stub, testLogger).
		IssueFreeBusyLink(w, issueFreeBusyLinkRequest(t, issueFreeBusyLinkBody(t, nil), &userID))

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != contentTypeJSON {
		t.Errorf("Content-Type: got %q", ct)
	}

	wantIn := freebusylinkuc.IssueLinkInput{
		RecipientNote: testFreeBusyNote,
		StartDate:     mustFreeBusyDate(t, 2026, time.December, 28),
		EndDate:       mustFreeBusyDate(t, 2027, time.January, 3),
		Weekdays:      []int{1, 2, 3, 4, 5},
		StartMinute:   540,
		EndMinute:     1080,
		Timezone:      valAsiaTokyoTZ,
		ExpiresAt:     time.Date(2027, time.January, 3, 15, 0, 0, 0, time.UTC),
	}
	if !reflect.DeepEqual(got, wantIn) {
		t.Errorf("input:\n got %+v\nwant %+v", got, wantIn)
	}

	var body struct {
		freeBusyLinkSummaryBody

		URL string `json:"url"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.URL != "/free-busy/plain-token" {
		t.Errorf("url: got %q, want %q", body.URL, "/free-busy/plain-token")
	}
	want := freeBusyLinkSummaryBody{
		ID: linkID, RecipientNote: testFreeBusyNote, StartDate: "2026-12-28", EndDate: "2027-01-03",
		Weekdays: []int{1, 2, 3, 4, 5}, StartMinute: 540, EndMinute: 1080, Timezone: valAsiaTokyoTZ,
		ExpiresAt: "2027-01-03T15:00:00Z", CreatedAt: "2026-12-25T12:00:00Z",
	}
	if !reflect.DeepEqual(body.freeBusyLinkSummaryBody, want) {
		t.Errorf("link:\n got %+v\nwant %+v", body.freeBusyLinkSummaryBody, want)
	}
}

func TestFreeBusyLinkHandler_IssueFreeBusyLink_NoRecipientNote_PassesEmptyNote(t *testing.T) {
	userID := uuid.New()
	stub := &stubIssueFreeBusyLinkExec{
		fn: func(_ context.Context, _ uuid.UUID, in freebusylinkuc.IssueLinkInput) (*freebusylinkuc.IssueLinkResult, error) {
			if in.RecipientNote != "" {
				t.Errorf("RecipientNote: got %q, want empty", in.RecipientNote)
			}
			return nil, &domain.ValidationError{Details: []domain.ValidationDetail{{Field: "f", Code: "C", Message: "m"}}}
		},
	}
	w := httptest.NewRecorder()

	newIssueFreeBusyLinkHandler(stub, testLogger).IssueFreeBusyLink(w,
		issueFreeBusyLinkRequest(t, issueFreeBusyLinkBody(t, map[string]any{keyRecipientNote: nil}), &userID))

	if !stub.called {
		t.Fatalf("use case was not called: %d %s", w.Code, w.Body.String())
	}
}

func TestFreeBusyLinkHandler_IssueFreeBusyLink_Unauthorized_Returns401(t *testing.T) {
	stub := &stubIssueFreeBusyLinkExec{}
	w := httptest.NewRecorder()

	newIssueFreeBusyLinkHandler(stub, testLogger).
		IssueFreeBusyLink(w, issueFreeBusyLinkRequest(t, issueFreeBusyLinkBody(t, nil), nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", w.Code, w.Body.String())
	}
	if stub.called {
		t.Error("use case was called")
	}
}

// SPEC-015 rejects these before any range check, with empty details.
func TestFreeBusyLinkHandler_IssueFreeBusyLink_MalformedBody_Returns400WithEmptyDetails(t *testing.T) {
	tests := []struct {
		name string
		body func(t *testing.T) string
	}{
		{name: "not JSON", body: func(*testing.T) string { return "{" }},
		{name: "empty body", body: func(*testing.T) string { return "" }},
		{name: "JSON null", body: func(*testing.T) string { return "null" }},
		{name: "trailing data after the object", body: func(t *testing.T) string {
			t.Helper()
			return issueFreeBusyLinkBody(t, nil) + "xyz"
		}},
		{name: "two concatenated objects", body: func(t *testing.T) string {
			t.Helper()
			return issueFreeBusyLinkBody(t, nil) + issueFreeBusyLinkBody(t, nil)
		}},
	}
	requiredFields := []string{
		keyStartDate, keyEndDate, keyWeekdays, keyStartMinute, keyEndMinute, keyTimezone, keyExpiresAt,
	}
	for _, field := range requiredFields {
		tests = append(tests, struct {
			name string
			body func(t *testing.T) string
		}{
			name: "missing " + field,
			body: func(t *testing.T) string {
				t.Helper()
				return issueFreeBusyLinkBody(t, map[string]any{field: nil})
			},
		}, struct {
			name string
			body func(t *testing.T) string
		}{
			name: "null " + field,
			body: func(t *testing.T) string {
				t.Helper()
				return strings.Replace(issueFreeBusyLinkBody(t, map[string]any{field: "__null__"}),
					`"__null__"`, "null", 1)
			},
		})
	}
	for _, tc := range []struct {
		name  string
		field string
		value any
	}{
		{name: "startMinute of wrong type", field: keyStartMinute, value: "540"},
		{name: "weekdays of wrong type", field: keyWeekdays, value: []string{"1"}},
		{name: "recipientNote of wrong type", field: keyRecipientNote, value: 1},
		{name: "startDate not YYYY-MM-DD", field: keyStartDate, value: "2026/12/28"},
		{name: "startDate not in the calendar", field: keyStartDate, value: "2027-02-30"},
		{name: "endDate with time", field: keyEndDate, value: "2027-01-03T00:00:00Z"},
		{name: "expiresAt with offset", field: keyExpiresAt, value: "2027-01-04T00:00:00+09:00"},
		{name: "expiresAt not a datetime", field: keyExpiresAt, value: "tomorrow"},
	} {
		tests = append(tests, struct {
			name string
			body func(t *testing.T) string
		}{
			name: tc.name,
			body: func(t *testing.T) string {
				t.Helper()
				return issueFreeBusyLinkBody(t, map[string]any{tc.field: tc.value})
			},
		})
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID := uuid.New()
			stub := &stubIssueFreeBusyLinkExec{}
			w := httptest.NewRecorder()

			newIssueFreeBusyLinkHandler(stub, testLogger).
				IssueFreeBusyLink(w, issueFreeBusyLinkRequest(t, tt.body(t), &userID))

			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
			body := decodeIssueErrorBody(t, w)
			if body.Code != codeValidationError {
				t.Errorf("code: got %q, want %q", body.Code, codeValidationError)
			}
			if body.Details == nil || len(body.Details) != 0 {
				t.Errorf("details: got %+v, want []", body.Details)
			}
			if stub.called {
				t.Error("use case was called")
			}
		})
	}
}

func TestFreeBusyLinkHandler_IssueFreeBusyLink_ValidationError_Returns400WithDetails(t *testing.T) {
	userID := uuid.New()
	stub := &stubIssueFreeBusyLinkExec{
		fn: func(context.Context, uuid.UUID, freebusylinkuc.IssueLinkInput) (*freebusylinkuc.IssueLinkResult, error) {
			return nil, &domain.ValidationError{Details: []domain.ValidationDetail{
				{Field: keyRecipientNote, Code: freebusylink.CodeFreeBusyLinkNoteTooLong, Message: "too long"},
				{Field: keyExpiresAt, Code: freebusylink.CodeFreeBusyLinkExpiresAtNotInFuture, Message: "past"},
			}}
		},
	}
	w := httptest.NewRecorder()

	newIssueFreeBusyLinkHandler(stub, testLogger).
		IssueFreeBusyLink(w, issueFreeBusyLinkRequest(t, issueFreeBusyLinkBody(t, nil), &userID))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	body := decodeIssueErrorBody(t, w)
	got := make([]string, len(body.Details))
	for i, d := range body.Details {
		got[i] = fmt.Sprintf("%s/%s", d.Field, d.Code)
	}
	want := []string{"recipientNote/NOTE_TOO_LONG", "expiresAt/EXPIRES_AT_NOT_IN_FUTURE"}
	if body.Code != codeValidationError || !reflect.DeepEqual(got, want) {
		t.Errorf("body: got %s %v, want %s %v", body.Code, got, codeValidationError, want)
	}
}

func TestFreeBusyLinkHandler_IssueFreeBusyLink_InternalError_Returns500(t *testing.T) {
	userID := uuid.New()
	stub := &stubIssueFreeBusyLinkExec{
		fn: func(context.Context, uuid.UUID, freebusylinkuc.IssueLinkInput) (*freebusylinkuc.IssueLinkResult, error) {
			return nil, errInternal
		},
	}
	logger, logs := newBufferLogger()
	w := httptest.NewRecorder()

	newIssueFreeBusyLinkHandler(stub, logger).
		IssueFreeBusyLink(w, issueFreeBusyLinkRequest(t, issueFreeBusyLinkBody(t, nil), &userID))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", w.Code, w.Body.String())
	}
	if body := decodeIssueErrorBody(t, w); body.Code != codeInternalError {
		t.Errorf("code: got %q, want %q", body.Code, codeInternalError)
	}
	if !strings.Contains(logs.String(), errInternal.Error()) {
		t.Errorf("log does not contain the error: %s", logs.String())
	}
}
