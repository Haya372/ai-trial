package handler_test

import (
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

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
)

const testFreeBusyNote = "Sample Inc."

type stubListFreeBusyLinksExec struct {
	fn func(ctx context.Context, userID uuid.UUID) ([]freebusylinkuc.LinkReadModel, error)
}

func (s *stubListFreeBusyLinksExec) Execute(
	ctx context.Context, userID uuid.UUID,
) ([]freebusylinkuc.LinkReadModel, error) {
	return s.fn(ctx, userID)
}

func listFreeBusyLinksRequest(t *testing.T, userID *uuid.UUID) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "/free-busy-links", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if userID != nil {
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.User, newStubUser(*userID, "u@ex.com", "U")))
	}
	return req
}

func mustFreeBusyDate(t *testing.T, y int, m time.Month, d int) freebusylink.LocalDate {
	t.Helper()
	ld, err := freebusylink.NewLocalDate(y, m, d)
	if err != nil {
		t.Fatalf("NewLocalDate: %v", err)
	}
	return ld
}

type freeBusyLinkSummaryBody struct {
	ID            uuid.UUID `json:"id"`
	RecipientNote string    `json:"recipientNote"`
	StartDate     string    `json:"startDate"`
	EndDate       string    `json:"endDate"`
	Weekdays      []int     `json:"weekdays"`
	StartMinute   int       `json:"startMinute"`
	EndMinute     int       `json:"endMinute"`
	Timezone      string    `json:"timezone"`
	ExpiresAt     string    `json:"expiresAt"`
	CreatedAt     string    `json:"createdAt"`
}

func TestFreeBusyLinkHandler_ListFreeBusyLinks_Success_Returns200InGivenOrder(t *testing.T) {
	userID := uuid.New()
	first, second := uuid.New(), uuid.New()
	jst := time.FixedZone("JST", 9*60*60)
	stub := &stubListFreeBusyLinksExec{
		fn: func(_ context.Context, uid uuid.UUID) ([]freebusylinkuc.LinkReadModel, error) {
			if uid != userID {
				t.Errorf("userID: got %v, want %v", uid, userID)
			}
			return []freebusylinkuc.LinkReadModel{
				{
					ID:            first,
					RecipientNote: testFreeBusyNote,
					StartDate:     mustFreeBusyDate(t, 2027, time.January, 4),
					EndDate:       mustFreeBusyDate(t, 2027, time.February, 28),
					Weekdays:      []int{1, 3, 5},
					StartMinute:   540,
					EndMinute:     1080,
					Timezone:      valAsiaTokyoTZ,
					// Non-UTC times check that the response is converted to UTC (ADR-036).
					ExpiresAt: time.Date(2027, time.March, 1, 0, 0, 0, 0, jst),
					CreatedAt: time.Date(2026, time.December, 25, 21, 0, 0, 0, jst),
				},
				{
					ID:          second,
					StartDate:   mustFreeBusyDate(t, 2028, time.January, 1),
					EndDate:     mustFreeBusyDate(t, 2028, time.January, 1),
					Weekdays:    []int{7},
					StartMinute: 0,
					EndMinute:   1440,
					Timezone:    "America/New_York",
					ExpiresAt:   time.Date(2028, time.January, 2, 5, 0, 0, 0, time.UTC),
					CreatedAt:   time.Date(2026, time.December, 24, 9, 0, 0, 0, time.UTC),
				},
			}, nil
		},
	}
	h := handler.NewFreeBusyLinkHandler(stub, &stubDeleteFreeBusyLinkExec{}, &stubIssueFreeBusyLinkExec{}, testLogger)
	w := httptest.NewRecorder()

	h.ListFreeBusyLinks(w, listFreeBusyLinksRequest(t, &userID))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != contentTypeJSON {
		t.Errorf("Content-Type: got %q", ct)
	}
	var body struct {
		Links []freeBusyLinkSummaryBody `json:"links"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	want := []freeBusyLinkSummaryBody{
		{
			ID: first, RecipientNote: testFreeBusyNote, StartDate: "2027-01-04", EndDate: "2027-02-28",
			Weekdays: []int{1, 3, 5}, StartMinute: 540, EndMinute: 1080, Timezone: valAsiaTokyoTZ,
			ExpiresAt: "2027-02-28T15:00:00Z", CreatedAt: "2026-12-25T12:00:00Z",
		},
		{
			ID: second, RecipientNote: "", StartDate: "2028-01-01", EndDate: "2028-01-01",
			Weekdays: []int{7}, StartMinute: 0, EndMinute: 1440, Timezone: "America/New_York",
			ExpiresAt: "2028-01-02T05:00:00Z", CreatedAt: "2026-12-24T09:00:00Z",
		},
	}
	if !reflect.DeepEqual(body.Links, want) {
		t.Errorf("links:\n got %+v\nwant %+v", body.Links, want)
	}
}

func TestFreeBusyLinkHandler_ListFreeBusyLinks_NoLinks_ReturnsEmptyArray(t *testing.T) {
	userID := uuid.New()
	stub := &stubListFreeBusyLinksExec{
		fn: func(context.Context, uuid.UUID) ([]freebusylinkuc.LinkReadModel, error) {
			return nil, nil
		},
	}
	h := handler.NewFreeBusyLinkHandler(stub, &stubDeleteFreeBusyLinkExec{}, &stubIssueFreeBusyLinkExec{}, testLogger)
	w := httptest.NewRecorder()

	h.ListFreeBusyLinks(w, listFreeBusyLinksRequest(t, &userID))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if got := strings.TrimSpace(w.Body.String()); got != `{"links":[]}` {
		t.Errorf("body: got %s, want {\"links\":[]}", got)
	}
}

func TestFreeBusyLinkHandler_ListFreeBusyLinks_Unauthorized_Returns401(t *testing.T) {
	stub := &stubListFreeBusyLinksExec{
		fn: func(context.Context, uuid.UUID) ([]freebusylinkuc.LinkReadModel, error) {
			t.Error("use case must not run without a user")
			return nil, nil
		},
	}
	h := handler.NewFreeBusyLinkHandler(stub, &stubDeleteFreeBusyLinkExec{}, &stubIssueFreeBusyLinkExec{}, testLogger)
	w := httptest.NewRecorder()

	h.ListFreeBusyLinks(w, listFreeBusyLinksRequest(t, nil))

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestFreeBusyLinkHandler_ListFreeBusyLinks_InternalError_Returns500(t *testing.T) {
	userID := uuid.New()
	stub := &stubListFreeBusyLinksExec{
		fn: func(context.Context, uuid.UUID) ([]freebusylinkuc.LinkReadModel, error) {
			return nil, errInternal
		},
	}
	logger, logs := newBufferLogger()
	h := handler.NewFreeBusyLinkHandler(stub, &stubDeleteFreeBusyLinkExec{}, &stubIssueFreeBusyLinkExec{}, logger)
	w := httptest.NewRecorder()

	h.ListFreeBusyLinks(w, listFreeBusyLinksRequest(t, &userID))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
	if !strings.Contains(logs.String(), errInternal.Error()) {
		t.Errorf("expected the internal error to be logged, got:\n%s", logs.String())
	}
}

type stubDeleteFreeBusyLinkExec struct {
	fn func(ctx context.Context, userID, id uuid.UUID) error
}

func (s *stubDeleteFreeBusyLinkExec) Execute(ctx context.Context, userID, id uuid.UUID) error {
	if s.fn == nil {
		return errUnexpected
	}
	return s.fn(ctx, userID, id)
}

func deleteFreeBusyLinkRequest(t *testing.T, id string, userID *uuid.UUID) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodDelete, "/free-busy-links/"+id, http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	if userID != nil {
		ctx = context.WithValue(ctx, ctxkey.User, newStubUser(*userID, "u@ex.com", "U"))
	}
	return req.WithContext(ctx)
}

func newDeleteFreeBusyLinkHandler(stub *stubDeleteFreeBusyLinkExec, logger *slog.Logger) *handler.FreeBusyLinkHandler {
	return handler.NewFreeBusyLinkHandler(&stubListFreeBusyLinksExec{}, stub, &stubIssueFreeBusyLinkExec{}, logger)
}

func TestFreeBusyLinkHandler_DeleteFreeBusyLink_Success_Returns204(t *testing.T) {
	userID := uuid.New()
	linkID := uuid.New()
	stub := &stubDeleteFreeBusyLinkExec{
		fn: func(_ context.Context, uid, id uuid.UUID) error {
			if uid != userID {
				t.Errorf("userID: got %v, want %v", uid, userID)
			}
			if id != linkID {
				t.Errorf("id: got %v, want %v", id, linkID)
			}
			return nil
		},
	}
	w := httptest.NewRecorder()

	newDeleteFreeBusyLinkHandler(stub, testLogger).
		DeleteFreeBusyLink(w, deleteFreeBusyLinkRequest(t, linkID.String(), &userID))

	if w.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", w.Code, w.Body.String())
	}
	if w.Body.Len() != 0 {
		t.Errorf("expected an empty body, got %q", w.Body.String())
	}
}

func TestFreeBusyLinkHandler_DeleteFreeBusyLink_Unauthorized_Returns401(t *testing.T) {
	w := httptest.NewRecorder()

	newDeleteFreeBusyLinkHandler(&stubDeleteFreeBusyLinkExec{}, testLogger).
		DeleteFreeBusyLink(w, deleteFreeBusyLinkRequest(t, uuid.NewString(), nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
	if code, _ := decodeErrorBody(t, w); code != codeUnauthorized {
		t.Errorf("code: got %q, want UNAUTHORIZED", code)
	}
}

func TestFreeBusyLinkHandler_DeleteFreeBusyLink_InvalidID_Returns400(t *testing.T) {
	userID := uuid.New()
	w := httptest.NewRecorder()

	// The stub returns errUnexpected (500) if the usecase is reached.
	newDeleteFreeBusyLinkHandler(&stubDeleteFreeBusyLinkExec{}, testLogger).
		DeleteFreeBusyLink(w, deleteFreeBusyLinkRequest(t, "not-a-uuid", &userID))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	code, details := decodeErrorBody(t, w)
	if code != codeValidationError {
		t.Errorf("code: got %q, want VALIDATION_ERROR", code)
	}
	if len(details) != 0 {
		t.Errorf("expected no details, got %v", details)
	}
}

func TestFreeBusyLinkHandler_DeleteFreeBusyLink_NotFound_Returns404(t *testing.T) {
	userID := uuid.New()
	stub := &stubDeleteFreeBusyLinkExec{
		fn: func(context.Context, uuid.UUID, uuid.UUID) error {
			return fmt.Errorf("delete free busy link: %w", freebusylink.ErrFreeBusyLinkNotFound)
		},
	}
	w := httptest.NewRecorder()

	newDeleteFreeBusyLinkHandler(stub, testLogger).
		DeleteFreeBusyLink(w, deleteFreeBusyLinkRequest(t, uuid.NewString(), &userID))

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
	if code, _ := decodeErrorBody(t, w); code != codeNotFound {
		t.Errorf("code: got %q, want NOT_FOUND", code)
	}
}

func TestFreeBusyLinkHandler_DeleteFreeBusyLink_InternalError_Returns500(t *testing.T) {
	userID := uuid.New()
	stub := &stubDeleteFreeBusyLinkExec{
		fn: func(context.Context, uuid.UUID, uuid.UUID) error { return errInternal },
	}
	logger, logs := newBufferLogger()
	w := httptest.NewRecorder()

	newDeleteFreeBusyLinkHandler(stub, logger).
		DeleteFreeBusyLink(w, deleteFreeBusyLinkRequest(t, uuid.NewString(), &userID))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
	if code, _ := decodeErrorBody(t, w); code != codeInternalError {
		t.Errorf("code: got %q, want INTERNAL_ERROR", code)
	}
	if !strings.Contains(logs.String(), errInternal.Error()) {
		t.Errorf("expected the internal error to be logged, got:\n%s", logs.String())
	}
}
