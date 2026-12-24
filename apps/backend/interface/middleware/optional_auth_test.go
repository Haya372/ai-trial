package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/session"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/middleware"
)

func TestOptionalAuth_noCookie_callsNextWithoutUser(t *testing.T) {
	ctrl := gomock.NewController(t)
	sessRepo := sessionmock.NewMockRepository(ctrl)
	userRepo := usermock.NewMockRepository(ctrl)

	called := false
	var capturedUser user.User
	mw := middleware.OptionalAuth(sessRepo, userRepo, testLogger)
	h := mw(nextHandlerCapture(&called, &capturedUser))

	req := requestWithCookie(t, "")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if !called {
		t.Error("expected next handler to be called")
	}
	if capturedUser != nil {
		t.Errorf("expected nil user in context, got %v", capturedUser)
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestOptionalAuth_sessionNotFound_callsNextWithoutUser(t *testing.T) {
	ctrl := gomock.NewController(t)
	sessRepo := sessionmock.NewMockRepository(ctrl)
	userRepo := usermock.NewMockRepository(ctrl)
	sessRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(nil, nil)

	called := false
	var capturedUser user.User
	mw := middleware.OptionalAuth(sessRepo, userRepo, testLogger)
	h := mw(nextHandlerCapture(&called, &capturedUser))

	req := requestWithCookie(t, uuid.New().String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if !called {
		t.Error("expected next handler to be called")
	}
	if capturedUser != nil {
		t.Errorf("expected nil user in context, got %v", capturedUser)
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestOptionalAuth_sessionRepoError_callsNextWithoutUser(t *testing.T) {
	ctrl := gomock.NewController(t)
	sessRepo := sessionmock.NewMockRepository(ctrl)
	userRepo := usermock.NewMockRepository(ctrl)
	sessRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(nil, errDB)

	called := false
	var capturedUser user.User
	mw := middleware.OptionalAuth(sessRepo, userRepo, testLogger)
	h := mw(nextHandlerCapture(&called, &capturedUser))

	req := requestWithCookie(t, uuid.New().String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if !called {
		t.Error("expected next handler to be called")
	}
	if capturedUser != nil {
		t.Errorf("expected nil user in context, got %v", capturedUser)
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestOptionalAuth_userNotFound_callsNextWithoutUser(t *testing.T) {
	ctrl := gomock.NewController(t)
	sessID := uuid.New()
	token := session.NewToken("test-session-token")
	userID := uuid.New()

	sess := sessiontest.New(t, sessID, userID, time.Now().Add(time.Hour))
	sessRepo := sessionmock.NewMockRepository(ctrl)
	userRepo := usermock.NewMockRepository(ctrl)
	sessRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), token.Hash()).Return(sess, nil)
	userRepo.EXPECT().FindByID(gomock.Any(), userID).Return(nil, nil)

	called := false
	var capturedUser user.User
	mw := middleware.OptionalAuth(sessRepo, userRepo, testLogger)
	h := mw(nextHandlerCapture(&called, &capturedUser))

	req := requestWithCookie(t, token.String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if !called {
		t.Error("expected next handler to be called")
	}
	if capturedUser != nil {
		t.Errorf("expected nil user in context, got %v", capturedUser)
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestOptionalAuth_validSession_setsUserInContext(t *testing.T) {
	assertValidSessionSetsUser(t, middleware.OptionalAuth)
}

func TestOptionalAuth_validSession_setsSessionInContext(t *testing.T) {
	ctrl := gomock.NewController(t)
	token, userID, sessRepo, userRepo := setupValidSessionMocks(t, ctrl)

	var got session.Session
	h := middleware.OptionalAuth(sessRepo, userRepo, testLogger)(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got, _ = r.Context().Value(ctxkey.Session).(session.Session)
		}))
	h.ServeHTTP(httptest.NewRecorder(), requestWithCookie(t, token.String()))

	if got == nil || got.UserID() != userID {
		t.Errorf("expected session of user %v in context, got %v", userID, got)
	}
}
