//go:build integration

package handler_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/securetoken"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
)

const freeBusyPublisherName = "Hanako"

// buildFreeBusyTestRouter serves the free/busy viewing endpoint with real
// repositories.
func buildFreeBusyTestRouter() *chi.Mux {
	logger := slog.New(slog.DiscardHandler)
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	txMgr := db.NewPgxTxManager(routeTestPool)

	signup := authuc.NewSignupCommand(userRepo, sessRepo, txMgr, usecase.RealClock{})
	auth := handler.NewAuthHandler(signup, newRouteTestLoginCommand(userRepo, sessRepo, txMgr),
		authuc.NewLogoutCommand(sessRepo, txMgr), testMeterProvider, logger)
	fb := handler.NewFreeBusyHandler(freebusylinkuc.NewViewFreeBusyQuery(
		repository.NewFreeBusyLinkViewQueryRepository(routeTestPool, testTracerProvider),
		repository.NewFreeBusyQueryRepository(routeTestPool, testTracerProvider),
		usecase.RealClock{},
	), logger)

	r := chi.NewRouter()
	r.Post("/auth/signup", auth.Signup)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/auth/me", auth.GetMe)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/free-busy/{token}", fb.GetFreeBusy)
	return r
}

func getFreeBusyRoute(t *testing.T, router *chi.Mux, cookie *http.Cookie, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/free-busy/"+token, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// insertFreeBusyViewLink stores a UTC link for the single day `day`, every
// weekday, 9:00 to 18:00, so the expected slots don't depend on the zone or
// the weekday the test runs on.
func insertFreeBusyViewLink(t *testing.T, userID, token string, day, expiresAt time.Time) {
	t.Helper()
	_, err := routeTestPool.Exec(t.Context(),
		`INSERT INTO free_busy_links (
		    user_id, token_hash, start_date, end_date,
		    weekday_mask, start_minute, end_minute, timezone, expires_at
		)
		VALUES ($1, $2, $3, $3, 127, 540, 1080, 'UTC', $4)`,
		userID, securetoken.Hash(token), day.Format(time.DateOnly), expiresAt,
	)
	if err != nil {
		t.Fatalf("insert free_busy_links: %v", err)
	}
}

func setRouteTestDisplayName(t *testing.T, userID, name string) {
	t.Helper()
	if _, err := routeTestPool.Exec(t.Context(),
		"UPDATE users SET display_name = $2 WHERE id = $1", userID, name); err != nil {
		t.Fatalf("update display_name: %v", err)
	}
}

func TestRoute_GetFreeBusy_unauthenticated_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyTestRouter()

	rec := getFreeBusyRoute(t, router, nil, "fb-unauthenticated")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

// The busy slots come from the publisher's own and subscribed events only,
// never the viewer's, and the body carries nothing about the events but
// their times (SPEC-015).
func TestRoute_GetFreeBusy_returnsPublisherSlotsWithoutEventDetails(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyTestRouter()
	publisherCookie := signupAndGetCookie(t, router, "fb-view-publisher@ex.com")
	publisherID := getUserIDFromCookie(t, router, publisherCookie)
	setRouteTestDisplayName(t, publisherID, freeBusyPublisherName)
	viewerCookie := signupAndGetCookie(t, router, "fb-view-viewer@ex.com")
	viewerID := getUserIDFromCookie(t, router, viewerCookie)
	sharerCookie := signupAndGetCookie(t, router, "fb-view-sharer@ex.com")
	sharerID := getUserIDFromCookie(t, router, sharerCookie)

	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	at := func(hour int) time.Time { return day.Add(time.Duration(hour) * time.Hour) }
	insertFreeBusyViewLink(t, publisherID, "fb-view-token", day, day.AddDate(0, 0, 1))
	insertRouteTestEvent(t, publisherID, "Secret own meeting", at(10), at(11))
	shared := insertRouteTestEvent(t, sharerID, "Secret shared meeting", at(13), at(14))
	insertRouteTestEventSubscription(t, shared, publisherID)
	insertRouteTestEvent(t, viewerID, "Viewer meeting", at(15), at(16))

	rec := getFreeBusyRoute(t, router, viewerCookie, "fb-view-token")

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	slot := func(from, to int, status string) string {
		return fmt.Sprintf(`{"endAt":%q,"startAt":%q,"status":%q}`,
			at(to).Format(time.RFC3339), at(from).Format(time.RFC3339), status)
	}
	want := `{"days":[{"date":"` + day.Format(time.DateOnly) + `","slots":[` +
		strings.Join([]string{
			slot(9, 10, "free"), slot(10, 11, "busy"), slot(11, 13, "free"),
			slot(13, 14, "busy"), slot(14, 18, "free"),
		}, ",") +
		`]}],"endMinute":1080,"publisherDisplayName":"` + freeBusyPublisherName +
		`","startMinute":540,"timezone":"UTC"}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body:\n got %s\nwant %s", got, want)
	}
}

func TestRoute_GetFreeBusy_invalidLink_returns404Or410(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyTestRouter()
	publisherCookie := signupAndGetCookie(t, router, "fb-err-publisher@ex.com")
	publisherID := getUserIDFromCookie(t, router, publisherCookie)
	deletedCookie := signupAndGetCookie(t, router, "fb-err-deleted@ex.com")
	deletedID := getUserIDFromCookie(t, router, deletedCookie)
	viewerCookie := signupAndGetCookie(t, router, "fb-err-viewer@ex.com")

	now := time.Now().UTC()
	day := now.Truncate(24*time.Hour).AddDate(0, 0, 1)
	insertFreeBusyViewLink(t, publisherID, "fb-err-expired", day, now.Add(-time.Minute))
	insertFreeBusyViewLink(t, deletedID, "fb-err-deleted", day, day.AddDate(0, 0, 1))
	if _, err := routeTestPool.Exec(t.Context(), "DELETE FROM users WHERE id = $1", deletedID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	cases := []struct {
		name       string
		token      string
		wantStatus int
		wantCode   string
	}{
		{"unknown token is 404", "fb-err-unknown", http.StatusNotFound, codeNotFound},
		{"malformed token is 404", "not*base64!", http.StatusNotFound, codeNotFound},
		{"deleted publisher is 404", "fb-err-deleted", http.StatusNotFound, codeNotFound},
		{"expired link is 410", "fb-err-expired", http.StatusGone, codeGone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := getFreeBusyRoute(t, router, viewerCookie, tc.token)

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}
			if code, _ := decodeErrorBody(t, rec); code != tc.wantCode {
				t.Errorf("code: got %q, want %s", code, tc.wantCode)
			}
		})
	}
}
