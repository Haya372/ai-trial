package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
)

// resolveSessionUser looks up the session and its user for the session cookie
// on r. The user is nil when there is no session or the session is
// expired/invalid/missing its user. It returns a non-nil error only for an
// unexpected repository failure.
func resolveSessionUser(
	ctx context.Context,
	r *http.Request,
	sessionRepo session.Repository,
	userRepo user.Repository,
	logger *slog.Logger,
) (session.Session, user.User, error) {
	cookie, err := r.Cookie("session_id")
	if errors.Is(err, http.ErrNoCookie) {
		logger.Warn("session cookie not found", "path", route.Pattern(r))
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if cookie.Value == "" {
		logger.Warn("empty session cookie", "path", route.Pattern(r))
		return nil, nil, nil
	}
	sess, err := sessionRepo.FindActiveByTokenHash(ctx, session.NewToken(cookie.Value).Hash())
	if err != nil {
		return nil, nil, err
	}
	if sess == nil {
		logger.Warn("session not found or expired", "path", route.Pattern(r))
		return nil, nil, nil
	}
	u, err := userRepo.FindByID(ctx, sess.UserID())
	if err != nil {
		return nil, nil, err
	}
	if u == nil {
		logger.Error("data inconsistency: user not found for active session",
			"user_id", sess.UserID(),
			"path", route.Pattern(r),
		)
	}
	return sess, u, nil
}

func RequireAuth(
	sessionRepo session.Repository,
	userRepo user.Repository,
	logger *slog.Logger,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sess, u, err := resolveSessionUser(r.Context(), r, sessionRepo, userRepo, logger)
			if err != nil {
				logger.Error("failed to resolve session user", "error", err, "path", route.Pattern(r))
				response.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			if u == nil {
				response.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			ctx := context.WithValue(r.Context(), ctxkey.User, u)
			ctx = context.WithValue(ctx, ctxkey.Session, sess)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func OptionalAuth(
	sessionRepo session.Repository,
	userRepo user.Repository,
	logger *slog.Logger,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sess, u, err := resolveSessionUser(r.Context(), r, sessionRepo, userRepo, logger)
			if err != nil {
				logger.Error("failed to resolve session user in optional auth", "error", err, "path", route.Pattern(r))
			}
			if u != nil {
				ctx := context.WithValue(r.Context(), ctxkey.User, u)
				// Also set ctxkey.Session so handlers that need the session
				// (e.g. reauth authorization) can access it without RequireAuth
				// (SPEC-014).
				ctx = context.WithValue(ctx, ctxkey.Session, sess)
				r = r.WithContext(ctx)
			}
			next.ServeHTTP(w, r)
		})
	}
}
