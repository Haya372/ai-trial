//go:build integration

package handler_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func deleteFreeBusyLink(t *testing.T, router *chi.Mux, id string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/free-busy-links/"+id, http.NoBody)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func countFreeBusyLinksByID(t *testing.T, id string) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(t.Context(),
		`SELECT COUNT(*) FROM free_busy_links WHERE id = $1`, id,
	).Scan(&n); err != nil {
		t.Fatalf("count free_busy_links: %v", err)
	}
	return n
}

func TestRoute_DeleteFreeBusyLink_unauthenticated_returns401(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()

	rec := deleteFreeBusyLink(t, router, uuid.NewString(), nil)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_DeleteFreeBusyLink_invalidID_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-delete-invalid@ex.com")

	rec := deleteFreeBusyLink(t, router, "not-a-uuid", cookie)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_DeleteFreeBusyLink_ownLink_returns204AndDisablesTheLink(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-delete@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	now := time.Now().UTC()
	id := insertFreeBusyLinksTestLink(t, userID, "hash-delete", "", now.Add(time.Hour), now)

	rec := deleteFreeBusyLink(t, router, id, cookie)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("expected an empty body, got %q", rec.Body.String())
	}
	// The view API looks the link up by token hash, so a deleted link is
	// shown as an invalid one (SPEC-015).
	repo := repository.NewFreeBusyLinkRepository(routeTestPool, testTracerProvider)
	if _, err := repo.FindByTokenHash(t.Context(), freebusylink.NewTokenHash("hash-delete")); !errors.Is(
		err, freebusylink.ErrFreeBusyLinkNotFound,
	) {
		t.Errorf("FindByTokenHash after delete: got %v, want ErrFreeBusyLinkNotFound", err)
	}
}

func TestRoute_DeleteFreeBusyLink_expiredLink_returns204(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-delete-expired@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	now := time.Now().UTC()
	id := insertFreeBusyLinksTestLink(t, userID, "hash-delete-expired", "", now.Add(-time.Minute), now.Add(-time.Hour))

	rec := deleteFreeBusyLink(t, router, id, cookie)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if n := countFreeBusyLinksByID(t, id); n != 0 {
		t.Errorf("rows after delete: got %d, want 0", n)
	}
}

func TestRoute_DeleteFreeBusyLink_alreadyDeleted_returns404(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-delete-twice@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	now := time.Now().UTC()
	id := insertFreeBusyLinksTestLink(t, userID, "hash-delete-twice", "", now.Add(time.Hour), now)
	if rec := deleteFreeBusyLink(t, router, id, cookie); rec.Code != http.StatusNoContent {
		t.Fatalf("first delete: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	rec := deleteFreeBusyLink(t, router, id, cookie)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_DeleteFreeBusyLink_nonExistentLink_returns404(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-delete-missing@ex.com")

	rec := deleteFreeBusyLink(t, router, uuid.NewString(), cookie)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRoute_DeleteFreeBusyLink_otherUsersLink_returns404AndKeepsIt(t *testing.T) {
	setupRouteTest(t)
	router := buildFreeBusyLinksTestRouter()
	cookie := signupAndGetCookie(t, router, "fbl-delete-me@ex.com")
	otherCookie := signupAndGetCookie(t, router, "fbl-delete-other@ex.com")
	otherID := getUserIDFromCookie(t, router, otherCookie)
	now := time.Now().UTC()
	id := insertFreeBusyLinksTestLink(t, otherID, "hash-delete-other", "", now.Add(time.Hour), now)

	rec := deleteFreeBusyLink(t, router, id, cookie)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
	if n := countFreeBusyLinksByID(t, id); n != 1 {
		t.Errorf("rows after delete by another user: got %d, want 1", n)
	}
}
