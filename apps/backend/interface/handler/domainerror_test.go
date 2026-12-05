package handler_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/interface/handler"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

func TestWriteDomainError_LimitExceeded_Returns429WithRetryAfter(t *testing.T) {
	retryAfter := 30 * time.Second
	err := &ratelimit.LimitExceededError{RetryAfter: retryAfter}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()

	handler.WriteDomainErrorForTest(rec, req, slog.New(slog.DiscardHandler), err, nil)

	resp := rec.Result()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusTooManyRequests)
	}
	got := resp.Header.Get("Retry-After")
	if got != "30" {
		t.Errorf("Retry-After = %q, want %q", got, "30")
	}
}

func TestWriteDomainError_LimitExceeded_RetryAfterRoundedUp(t *testing.T) {
	// 30.5秒→切り上げで31秒
	retryAfter := 30*time.Second + 500*time.Millisecond
	err := &ratelimit.LimitExceededError{RetryAfter: retryAfter}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()

	handler.WriteDomainErrorForTest(rec, req, slog.New(slog.DiscardHandler), err, nil)

	resp := rec.Result()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusTooManyRequests)
	}
	got := resp.Header.Get("Retry-After")
	if got != "31" {
		t.Errorf("Retry-After = %q, want %q", got, "31")
	}
}

func TestWriteDomainError_LimitExceeded_RetryAfterMinimumOne(t *testing.T) {
	// 0秒→最小値1秒
	err := &ratelimit.LimitExceededError{RetryAfter: 0}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()

	handler.WriteDomainErrorForTest(rec, req, slog.New(slog.DiscardHandler), err, nil)

	resp := rec.Result()
	got := resp.Header.Get("Retry-After")
	if got != "1" {
		t.Errorf("Retry-After = %q, want %q (minimum 1)", got, "1")
	}
}
