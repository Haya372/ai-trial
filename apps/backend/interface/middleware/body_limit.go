package middleware

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"github.com/Haya372/ai-trial/backend/interface/handler/response"
)

// MaxRequestBodyBytes is the request body limit for every route (ADR-054).
const MaxRequestBodyBytes int64 = 1 << 20

// LimitRequestBody rejects a request body larger than limit with 413 before
// any handler reads it (ADR-054). The body is read here, up to the limit, so
// that no handler has to tell a size error apart from a malformed body.
func LimitRequestBody(limit int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body == nil || r.Body == http.NoBody {
				next.ServeHTTP(w, r)
				return
			}
			if r.ContentLength > limit {
				writePayloadTooLarge(w)
				return
			}
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
			if err != nil {
				if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
					writePayloadTooLarge(w)
					return
				}
				response.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid request body")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			next.ServeHTTP(w, r)
		})
	}
}

func writePayloadTooLarge(w http.ResponseWriter) {
	response.WriteError(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Request body too large")
}
