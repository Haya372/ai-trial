//go:build integration

package handler_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
)

func buildListFreeBusyLinksTestRouter() *chi.Mux {
	logger := slog.New(slog.DiscardHandler)
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	txMgr := db.NewPgxTxManager(routeTestPool)

	signup := authuc.NewSignupCommand(userRepo, sessRepo, txMgr, usecase.RealClock{})
	auth := handler.NewAuthHandler(signup, newRouteTestLoginCommand(userRepo, sessRepo, txMgr),
		authuc.NewLogoutCommand(sessRepo, txMgr), logger)
	fbl := handler.NewFreeBusyLinkHandler(
		freebusylinkuc.NewListLinksQuery(
			repository.NewFreeBusyLinkQueryRepository(routeTestPool, testTracerProvider), usecase.RealClock{},
		),
		logger,
	)

	r := chi.NewRouter()
	r.Post("/auth/signup", auth.Signup)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/auth/me", auth.GetMe)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/free-busy-links", fbl.ListFreeBusyLinks)
	return r
}

func insertListFreeBusyLinksTestLink(
	t *testing.T, userID, tokenHash, note string, expiresAt, createdAt time.Time,
) string {
	t.Helper()
	var id string
	err := routeTestPool.QueryRow(t.Context(),
		`INSERT INTO free_busy_links (
		    user_id, token_hash, recipient_note, start_date, end_date,
		    weekday_mask, start_minute, end_minute, timezone, expires_at, created_at
		)
		VALUES ($1, $2, $3, '2027-01-04', '2027-02-28', 21, 540, 1080, 'Asia/Tokyo', $4, $5)
		RETURNING id`,
		userID, tokenHash, note, expiresAt, createdAt,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert free_busy_links: %v", err)
	}
	return id
}

func getFreeBusyLinks(t *testing.T, router *chi.Mux, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/free-busy-links", nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRoute_ListFreeBusyLinks_unauthenticated_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildListFreeBusyLinksTestRouter()

	rec := getFreeBusyLinks(t, router, nil)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_ListFreeBusyLinks_noLinks_returnsEmptyArray(t *testing.T) {
	setupRouteTest(t)
	router := buildListFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-list-empty@ex.com")

	rec := getFreeBusyLinks(t, router, cookie)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"links":[]}` {
		t.Errorf("body: got %s, want {\"links\":[]}", got)
	}
}

func TestRoute_ListFreeBusyLinks_returnsOwnUnexpiredLinksNewestFirst(t *testing.T) {
	setupRouteTest(t)
	router := buildListFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-list@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	otherCookie := signupAndGetCookie(t, router, "fbl-list-other@ex.com")
	otherID := getUserIDFromCookie(t, router, otherCookie)

	now := time.Now().UTC().Truncate(time.Second)
	// Inserted oldest first so that insertion order alone cannot pass.
	older := insertListFreeBusyLinksTestLink(t, userID, "hash-older", "", now.Add(time.Hour), now.Add(-2*time.Hour))
	newer := insertListFreeBusyLinksTestLink(
		t, userID, "hash-newer", testFreeBusyNote, now.Add(24*time.Hour), now.Add(-time.Hour),
	)
	insertListFreeBusyLinksTestLink(t, userID, "hash-expired", "expired", now.Add(-time.Minute), now.Add(-3*time.Hour))
	insertListFreeBusyLinksTestLink(t, otherID, "hash-other", "other", now.Add(time.Hour), now.Add(-30*time.Minute))

	rec := getFreeBusyLinks(t, router, cookie)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Links []map[string]any `json:"links"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Links) != 2 {
		t.Fatalf("links: got %d, want 2: %v", len(body.Links), body.Links)
	}
	if body.Links[0]["id"] != newer || body.Links[1]["id"] != older {
		t.Fatalf("ids: got [%v %v], want [%s %s]", body.Links[0]["id"], body.Links[1]["id"], newer, older)
	}
	// The full field set also shows that no token or URL is returned (SPEC-015).
	want := map[string]any{
		"id":            newer,
		"recipientNote": testFreeBusyNote,
		"startDate":     "2027-01-04",
		"endDate":       "2027-02-28",
		"weekdays":      []any{1.0, 3.0, 5.0},
		"startMinute":   540.0,
		"endMinute":     1080.0,
		"timezone":      valAsiaTokyoTZ,
		"expiresAt":     now.Add(24 * time.Hour).Format(time.RFC3339),
		"createdAt":     now.Add(-time.Hour).Format(time.RFC3339),
	}
	if !reflect.DeepEqual(body.Links[0], want) {
		t.Errorf("links[0]:\n got %v\nwant %v", body.Links[0], want)
	}
}
