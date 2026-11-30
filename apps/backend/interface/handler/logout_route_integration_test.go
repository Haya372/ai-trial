//go:build integration

package handler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoute_Logout_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/logout", nil)
	if code := responseCode(t, router, req); code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", code)
	}
}

func TestRoute_Logout_deletesSessionFromDB(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	cookie := signupAndGetCookie(t, router, "dellogout@ex.com")
	assertSessionExistsInDB(t, cookie.Value)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/logout", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	assertSessionNotExistsInDB(t, cookie.Value)
}

func TestRoute_Logout_reusingSessionAfterLogout_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	cookie := signupAndGetCookie(t, router, "reuse@ex.com")

	logoutReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/logout", nil)
	logoutReq.AddCookie(cookie)
	router.ServeHTTP(httptest.NewRecorder(), logoutReq)

	getMeReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/me", nil)
	getMeReq.AddCookie(cookie)
	if code := responseCode(t, router, getMeReq); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", code)
	}
}
