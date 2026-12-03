//go:build integration

package handler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
)

func TestRoute_CancelSSOLink_validRequest_deletesOnlyItAndClearsCookie(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	alice := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "alice-cancel@ex.com"))
	bob := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "bob-cancel@ex.com"))
	token := insertRouteTestLinkRequest(t, alice, "alice-cancel@ex.com", time.Now())
	other := insertRouteTestLinkRequest(t, bob, "bob-cancel@ex.com", time.Now())

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, ssoLinkRouteRequest(t, http.MethodDelete, &token))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	assertSSOLinkCookieCleared(t, rec)
	if n := linkRequestCount(t, token); n != 0 {
		t.Errorf("cancelled link requests left = %d, want 0", n)
	}
	if n := linkRequestCount(t, other); n != 1 {
		t.Errorf("other user's link requests = %d, want 1", n)
	}
}

func TestRoute_CancelSSOLink_thenGet_returns410(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "cancel-get@ex.com"))
	token := insertRouteTestLinkRequest(t, userID, "cancel-get@ex.com", time.Now())
	router.ServeHTTP(httptest.NewRecorder(), ssoLinkRouteRequest(t, http.MethodDelete, &token))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, ssoLinkRouteRequest(t, http.MethodGet, &token))

	assertGoneBody(t, rec)
}

func TestRoute_CancelSSOLink_withoutCookieOrUnknownToken_returns204ClearingCookie(t *testing.T) {
	unknown := ssolinkrequest.NewToken("unknown-link-token")
	tests := []struct {
		name  string
		token *ssolinkrequest.Token
	}{
		{caseNoCookie, nil},
		{"unknown token", &unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupRouteTest(t)
			router := buildRouteTestRouter()

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, ssoLinkRouteRequest(t, http.MethodDelete, tt.token))

			if rec.Code != http.StatusNoContent {
				t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
			}
			assertSSOLinkCookieCleared(t, rec)
		})
	}
}
