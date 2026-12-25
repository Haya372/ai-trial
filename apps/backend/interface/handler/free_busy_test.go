package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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

const testFreeBusyToken = "plain-token"

type stubViewFreeBusyExec struct {
	fn func(ctx context.Context, token freebusylink.Token) (freebusylinkuc.ViewFreeBusyOutput, error)
}

func (s *stubViewFreeBusyExec) Execute(
	ctx context.Context, token freebusylink.Token,
) (freebusylinkuc.ViewFreeBusyOutput, error) {
	return s.fn(ctx, token)
}

func viewFreeBusyReturning(out freebusylinkuc.ViewFreeBusyOutput, err error) *stubViewFreeBusyExec {
	return &stubViewFreeBusyExec{
		fn: func(context.Context, freebusylink.Token) (freebusylinkuc.ViewFreeBusyOutput, error) { return out, err },
	}
}

// getFreeBusy routes through chi so the token comes from the path parameter
// as it does in production.
func getFreeBusy(t *testing.T, exec handler.ViewFreeBusyExecutor, loggedIn bool) *httptest.ResponseRecorder {
	t.Helper()
	logger, _ := newBufferLogger()
	return getFreeBusyWith(t, handler.NewFreeBusyHandler(exec, logger), loggedIn)
}

func getFreeBusyWith(t *testing.T, h *handler.FreeBusyHandler, loggedIn bool) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/free-busy/{token}", h.GetFreeBusy)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/free-busy/"+testFreeBusyToken, nil)
	if loggedIn {
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.User, newStubUser(uuid.New(), "v@ex.com", "V")))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestFreeBusyHandler_GetFreeBusy_Success_Returns200WithSlotsInUTC(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	at := func(day, hour int) time.Time { return time.Date(2027, time.January, day, hour, 0, 0, 0, jst) }
	stub := &stubViewFreeBusyExec{
		fn: func(_ context.Context, token freebusylink.Token) (freebusylinkuc.ViewFreeBusyOutput, error) {
			if token.String() != testFreeBusyToken {
				t.Errorf("token: got %q, want %q", token.String(), testFreeBusyToken)
			}
			return freebusylinkuc.ViewFreeBusyOutput{
				PublisherDisplayName: "Taro",
				Timezone:             valAsiaTokyoTZ,
				StartMinute:          540,
				EndMinute:            1440,
				Days: []freebusylink.DaySlots{
					{Date: mustFreeBusyDate(t, 2027, time.January, 4), Slots: []freebusylink.Slot{
						{StartAt: at(4, 9), EndAt: at(4, 10), Status: freebusylink.SlotBusy},
						{StartAt: at(4, 10), EndAt: at(5, 0), Status: freebusylink.SlotFree},
					}},
				},
			}, nil
		},
	}

	rec := getFreeBusy(t, stub, true)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	want := `{"days":[{"date":"2027-01-04","slots":[` +
		`{"endAt":"2027-01-04T01:00:00Z","startAt":"2027-01-04T00:00:00Z","status":"busy"},` +
		`{"endAt":"2027-01-04T15:00:00Z","startAt":"2027-01-04T01:00:00Z","status":"free"}]}],` +
		`"endMinute":1440,"publisherDisplayName":"Taro","startMinute":540,"timezone":"Asia/Tokyo"}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body:\n got %s\nwant %s", got, want)
	}
	if ct := rec.Header().Get("Content-Type"); ct != contentTypeJSON {
		t.Errorf("Content-Type: got %q, want application/json", ct)
	}
}

func TestFreeBusyHandler_GetFreeBusy_NoDays_ReturnsEmptyArray(t *testing.T) {
	rec := getFreeBusy(t, viewFreeBusyReturning(freebusylinkuc.ViewFreeBusyOutput{
		PublisherDisplayName: "Taro", Timezone: valAsiaTokyoTZ, StartMinute: 540, EndMinute: 1080,
		Days: []freebusylink.DaySlots{},
	}, nil), true)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"days":[]`) {
		t.Errorf("body: got %s, want days to be []", rec.Body.String())
	}
}

func TestFreeBusyHandler_GetFreeBusy_Unauthorized_Returns401(t *testing.T) {
	stub := &stubViewFreeBusyExec{
		fn: func(context.Context, freebusylink.Token) (freebusylinkuc.ViewFreeBusyOutput, error) {
			t.Error("use case must not run without a user")
			return freebusylinkuc.ViewFreeBusyOutput{}, nil
		},
	}

	rec := getFreeBusy(t, stub, false)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	if code, _ := decodeErrorBody(t, rec); code != codeUnauthorized {
		t.Errorf("code: got %q, want %s", code, codeUnauthorized)
	}
}

func TestFreeBusyHandler_GetFreeBusy_Errors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			"missing link is 404",
			fmt.Errorf("find free busy link: %w", freebusylink.ErrFreeBusyLinkNotFound),
			http.StatusNotFound, codeNotFound,
		},
		{"expired link is 410", freebusylink.ErrFreeBusyLinkExpired, http.StatusGone, codeGone},
		// A stored timezone that no longer loads fails the restore with the
		// issuance's domain error; it must not leak out as a 4xx (SPEC-015).
		{
			"stored timezone that no longer loads is 500",
			fmt.Errorf("reconstruct free busy link: %w", freebusylink.ErrFreeBusyLinkTimezoneInvalid),
			http.StatusInternalServerError, codeInternalError,
		},
		{"internal error is 500", errInternal, http.StatusInternalServerError, codeInternalError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := getFreeBusy(t, viewFreeBusyReturning(freebusylinkuc.ViewFreeBusyOutput{}, tc.err), true)

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}
			if code, _ := decodeErrorBody(t, rec); code != tc.wantCode {
				t.Errorf("code: got %q, want %s", code, tc.wantCode)
			}
		})
	}
}

func TestFreeBusyHandler_GetFreeBusy_InternalError_IsLogged(t *testing.T) {
	logger, logs := newBufferLogger()

	getFreeBusyWith(t, handler.NewFreeBusyHandler(
		viewFreeBusyReturning(freebusylinkuc.ViewFreeBusyOutput{}, errInternal), logger), true)

	if !strings.Contains(logs.String(), errInternal.Error()) {
		t.Errorf("expected the internal error to be logged, got:\n%s", logs.String())
	}
}
