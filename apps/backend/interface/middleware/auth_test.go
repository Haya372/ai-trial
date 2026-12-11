package middleware_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/session"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/middleware"
)

// authMiddlewareFactory matches the constructor signature shared by
// middleware.RequireAuth and middleware.OptionalAuth.
type authMiddlewareFactory func(session.Repository, user.Repository, *slog.Logger) func(http.Handler) http.Handler

// setupValidSessionMocks builds a session+user mock pair that resolves
// successfully, shared by the "valid session" tests of both middlewares.
func setupValidSessionMocks(t *testing.T, ctrl *gomock.Controller) (
	session.Token, uuid.UUID, *sessionmock.MockRepository, *usermock.MockRepository,
) {
	t.Helper()
	sessID := uuid.New()
	token := session.NewToken("test-session-token")
	userID := uuid.New()
	sess := session.New(sessID, userID, time.Now().Add(time.Hour))
	email, err := user.NewEmail("u@ex.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	u := user.New(userID, email, "U", user.NewPasswordFromHash("hash"))

	sessRepo := sessionmock.NewMockRepository(ctrl)
	userRepo := usermock.NewMockRepository(ctrl)
	sessRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), token.Hash()).Return(sess, nil)
	userRepo.EXPECT().FindByID(gomock.Any(), userID).Return(u, nil)
	return token, userID, sessRepo, userRepo
}

// assertValidSessionSetsUser exercises the "valid session" happy path shared
// by RequireAuth and OptionalAuth: next is called with the user in context.
func assertValidSessionSetsUser(t *testing.T, buildMW authMiddlewareFactory) {
	t.Helper()
	ctrl := gomock.NewController(t)
	token, userID, sessRepo, userRepo := setupValidSessionMocks(t, ctrl)

	called := false
	var capturedUser user.User
	mw := buildMW(sessRepo, userRepo, testLogger)
	h := mw(nextHandlerCapture(&called, &capturedUser))

	req := requestWithCookie(t, token.String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if !called {
		t.Error("expected next handler to be called")
	}
	if capturedUser == nil || capturedUser.ID() != userID {
		t.Errorf("expected user %v in context, got %v", userID, capturedUser)
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

const testSessionCookieName = "session_id"

func nextHandlerCapture(called *bool, capturedUser *user.User) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*called = true
		u, _ := r.Context().Value(ctxkey.User).(user.User)
		*capturedUser = u
		w.WriteHeader(http.StatusOK)
	})
}

func requestWithCookie(t *testing.T, cookieValue string) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/me", nil)
	if cookieValue != "" {
		//nolint:gosec // a request cookie in a test; Secure/HttpOnly do not apply
		req.AddCookie(&http.Cookie{Name: testSessionCookieName, Value: cookieValue})
	}
	return req
}

func TestRequireAuth_validSession_setsUserInContext_and_calls_next(t *testing.T) {
	assertValidSessionSetsUser(t, middleware.RequireAuth)
}

func TestRequireAuth_validSession_setsSessionInContext(t *testing.T) {
	ctrl := gomock.NewController(t)
	token, userID, sessRepo, userRepo := setupValidSessionMocks(t, ctrl)

	var got session.Session
	h := middleware.RequireAuth(sessRepo, userRepo, testLogger)(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got, _ = r.Context().Value(ctxkey.Session).(session.Session)
		}))
	h.ServeHTTP(httptest.NewRecorder(), requestWithCookie(t, token.String()))

	if got == nil || got.UserID() != userID {
		t.Errorf("expected the session of user %v in context, got %v", userID, got)
	}
}

func TestRequireAuth_noSessionCookie_returns401(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSessRepo := sessionmock.NewMockRepository(ctrl)
	mockUserRepo := usermock.NewMockRepository(ctrl)

	mw := middleware.RequireAuth(mockSessRepo, mockUserRepo, testLogger)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("next handler should not be called")
	}))

	req := requestWithCookie(t, "")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestRequireAuth_sessionNotFound_returns401(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSessRepo := sessionmock.NewMockRepository(ctrl)
	mockUserRepo := usermock.NewMockRepository(ctrl)
	mockSessRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(nil, nil)

	mw := middleware.RequireAuth(mockSessRepo, mockUserRepo, testLogger)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("next handler should not be called")
	}))

	req := requestWithCookie(t, uuid.New().String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestRequireAuth_sessionRepoError_returns401(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSessRepo := sessionmock.NewMockRepository(ctrl)
	mockUserRepo := usermock.NewMockRepository(ctrl)
	mockSessRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(nil, errDB)

	mw := middleware.RequireAuth(mockSessRepo, mockUserRepo, testLogger)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("next handler should not be called")
	}))

	req := requestWithCookie(t, uuid.New().String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestRequireAuth_userNotFound_returns401(t *testing.T) {
	ctrl := gomock.NewController(t)
	sessID := uuid.New()
	token := session.NewToken("test-session-token")
	userID := uuid.New()

	sess := session.New(sessID, userID, time.Now().Add(time.Hour))
	mockSessRepo := sessionmock.NewMockRepository(ctrl)
	mockUserRepo := usermock.NewMockRepository(ctrl)
	mockSessRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), token.Hash()).Return(sess, nil)
	mockUserRepo.EXPECT().FindByID(gomock.Any(), userID).Return(nil, user.ErrUserNotFound)

	mw := middleware.RequireAuth(mockSessRepo, mockUserRepo, testLogger)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("next handler should not be called")
	}))

	req := requestWithCookie(t, token.String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestRequireAuth_userNilWithNoError_returns401(t *testing.T) {
	ctrl := gomock.NewController(t)
	sessID := uuid.New()
	token := session.NewToken("test-session-token")
	userID := uuid.New()

	sess := session.New(sessID, userID, time.Now().Add(time.Hour))
	mockSessRepo := sessionmock.NewMockRepository(ctrl)
	mockUserRepo := usermock.NewMockRepository(ctrl)
	mockSessRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), token.Hash()).Return(sess, nil)
	mockUserRepo.EXPECT().FindByID(gomock.Any(), userID).Return(nil, nil)

	mw := middleware.RequireAuth(mockSessRepo, mockUserRepo, testLogger)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("next handler should not be called")
	}))

	req := requestWithCookie(t, token.String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestRequireAuth_emptyCookieValue_returns401WithoutLookup(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSessRepo := sessionmock.NewMockRepository(ctrl)
	mockUserRepo := usermock.NewMockRepository(ctrl)

	mw := middleware.RequireAuth(mockSessRepo, mockUserRepo, testLogger)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("next handler should not be called")
	}))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/me", nil)
	//nolint:gosec // a request cookie in a test; Secure/HttpOnly do not apply
	req.AddCookie(&http.Cookie{Name: testSessionCookieName, Value: ""})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}
