package middleware_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Haya372/ai-trial/backend/interface/middleware"
)

const testBodyLimit = 16

// errReadFailed stands in for a client that disconnects mid-body.
var errReadFailed = errors.New("read failed")

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errReadFailed }

// countingReader reports how many bytes the middleware pulled from the body.
type countingReader struct {
	r    io.Reader
	read int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n
	return n, err
}

// bodyEchoHandler records whether it was called and what body it read.
type bodyEchoHandler struct {
	called bool
	body   string
}

func (h *bodyEchoHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.called = true
	b, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	h.body = string(b)
	w.WriteHeader(http.StatusNoContent)
}

func serveBodyLimit(req *http.Request) (*httptest.ResponseRecorder, *bodyEchoHandler) {
	next := &bodyEchoHandler{}
	rec := httptest.NewRecorder()
	middleware.LimitRequestBody(testBodyLimit)(next).ServeHTTP(rec, req)
	return rec, next
}

func assertErrorBody(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode, wantMessage string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d", rec.Code, wantStatus)
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	if body.Code != wantCode {
		t.Errorf("code = %q, want %q", body.Code, wantCode)
	}
	if body.Message != wantMessage {
		t.Errorf("message = %q, want %q", body.Message, wantMessage)
	}
}

func TestLimitRequestBody_bodyAtLimit_passesBodyToNext(t *testing.T) {
	want := strings.Repeat("a", testBodyLimit)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(want))

	rec, next := serveBodyLimit(req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if next.body != want {
		t.Errorf("next read %q, want %q", next.body, want)
	}
}

func TestLimitRequestBody_noBody_callsNext(t *testing.T) {
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)

	rec, next := serveBodyLimit(req)

	if !next.called {
		t.Fatal("next was not called")
	}
	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
}

func TestLimitRequestBody_contentLengthOverLimit_returns413WithoutReading(t *testing.T) {
	body := &countingReader{r: strings.NewReader(strings.Repeat("a", testBodyLimit+1))}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)
	req.ContentLength = testBodyLimit + 1

	rec, next := serveBodyLimit(req)

	assertErrorBody(t, rec, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Request body too large")
	if next.called {
		t.Error("next was called")
	}
	if body.read != 0 {
		t.Errorf("read %d bytes, want 0", body.read)
	}
}

// Without Content-Length (chunked), the size is only known while reading.
func TestLimitRequestBody_unknownLengthOverLimit_returns413AndStopsReading(t *testing.T) {
	body := &countingReader{r: strings.NewReader(strings.Repeat("a", testBodyLimit*100))}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)
	req.ContentLength = -1

	rec, next := serveBodyLimit(req)

	assertErrorBody(t, rec, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Request body too large")
	if next.called {
		t.Error("next was called")
	}
	// One byte past the limit is enough to know the body is too large.
	if body.read > testBodyLimit+1 {
		t.Errorf("read %d bytes, want at most %d", body.read, testBodyLimit+1)
	}
}

func TestLimitRequestBody_readError_returns400(t *testing.T) {
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", failingReader{})
	req.ContentLength = -1

	rec, next := serveBodyLimit(req)

	assertErrorBody(t, rec, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid request body")
	if next.called {
		t.Error("next was called")
	}
}
