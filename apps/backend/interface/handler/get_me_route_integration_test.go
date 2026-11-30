//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoute_GetMe_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/me", nil)
	if code := responseCode(t, router, req); code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", code)
	}
}

func TestRoute_Signup_then_GetMe_returns_user(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	cookie := signupAndGetCookie(t, router, "getme@ex.com")

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/me", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body[fieldEmail] != "getme@ex.com" {
		t.Errorf("expected email getme@ex.com, got %v", body[fieldEmail])
	}
}
