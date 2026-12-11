package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	metricReauthentications = "reauthentications_total"
	labelMethod             = "method"
	reauthMethodPassword    = "password"

	msgPasswordIncorrect = "Password is incorrect"
	msgNoPasswordSet     = "Account has no password" //nolint:gosec // an error message, not a credential
)

// ReauthenticatePasswordExecutor is satisfied by
// authuc.ReauthenticatePasswordCommand.
type ReauthenticatePasswordExecutor interface {
	Execute(ctx context.Context, in authuc.ReauthenticatePasswordInput) error
}

type ReauthenticationHandler struct {
	password ReauthenticatePasswordExecutor
	counter  metric.Int64Counter
	logger   *slog.Logger
}

func NewReauthenticationHandler(
	p ReauthenticatePasswordExecutor, mp metric.MeterProvider, logger *slog.Logger,
) *ReauthenticationHandler {
	counter, err := mp.Meter("reauthentication").Int64Counter(metricReauthentications,
		metric.WithDescription("Total reauthentication attempts"))
	if err != nil {
		otel.Handle(err)
	}
	return &ReauthenticationHandler{password: p, counter: counter, logger: logger}
}

// ReauthenticateWithPassword handles POST /auth/me/reauthentications. It does
// not count a 401, like one RequireAuth answers before the handler runs.
func (h *ReauthenticationHandler) ReauthenticateWithPassword(w http.ResponseWriter, r *http.Request) {
	u, okUser := r.Context().Value(ctxkey.User).(user.User)
	sess, okSession := r.Context().Value(ctxkey.Session).(session.Session)
	if !okUser || !okSession {
		h.logger.Warn("unauthorized reauthentication", "path", route.Pattern(r))
		writeReauthUnauthorized(w)
		return
	}

	var body api.ReauthenticateWithPasswordJSONRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.count(r.Context(), "error_validation")
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	err := h.password.Execute(r.Context(), authuc.ReauthenticatePasswordInput{
		User: u, Session: sess, Password: body.Password,
	})
	if err != nil {
		h.writePasswordError(w, r, u, err)
		return
	}
	h.count(r.Context(), "success")
	w.WriteHeader(http.StatusNoContent)
}

func (h *ReauthenticationHandler) writePasswordError(
	w http.ResponseWriter, r *http.Request, u user.User, err error,
) {
	var ve *domain.ValidationError

	switch {
	case errors.As(err, &ve):
		h.count(r.Context(), "error_validation")
		writeValidationError(w, ve)

	case errors.Is(err, user.ErrPasswordMismatch):
		h.count(r.Context(), "password_mismatch")
		h.writePasswordMismatch(w, r, u, user.CodePasswordMismatch)

	case errors.Is(err, authuc.ErrReauthenticationLocked):
		h.count(r.Context(), "locked")
		h.writePasswordMismatch(w, r, u, authuc.CodeReauthenticationLocked)

	case errors.Is(err, user.ErrPasswordNotSet):
		h.count(r.Context(), "password_not_set")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgNoPasswordSet,
			[]response.ErrorDetail{{Code: user.CodePasswordNotSet, Message: msgNoPasswordSet}})

	// The user withdrew or logged out after RequireAuth resolved the session.
	case errors.Is(err, user.ErrUserNotFound):
		h.writeSignedOut(w, r, u, user.CodeUserNotFound)

	case errors.Is(err, session.ErrSessionNotFound):
		h.writeSignedOut(w, r, u, session.CodeSessionNotFound)

	default:
		h.count(r.Context(), "error_internal")
		h.logger.Error("failed to reauthenticate with password",
			"error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

// writePasswordMismatch also answers a locked account, so that the response
// does not reveal the lock (SPEC-014).
func (h *ReauthenticationHandler) writePasswordMismatch(
	w http.ResponseWriter, r *http.Request, u user.User, reason string,
) {
	h.logger.Warn("reauthentication failed", "user_id", u.ID(), "reason", reason, "path", route.Pattern(r))
	response.WriteValidationError(w, []response.ErrorDetail{{
		Field: "password", Code: user.CodePasswordMismatch, Message: msgPasswordIncorrect,
	}})
}

func (h *ReauthenticationHandler) writeSignedOut(
	w http.ResponseWriter, r *http.Request, u user.User, reason string,
) {
	h.logger.Warn("unauthorized reauthentication", "user_id", u.ID(), "reason", reason, "path", route.Pattern(r))
	writeReauthUnauthorized(w)
}

func writeReauthUnauthorized(w http.ResponseWriter) {
	response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
}

func (h *ReauthenticationHandler) count(ctx context.Context, result string) {
	h.counter.Add(ctx, 1, metric.WithAttributes(
		attribute.String(labelMethod, reauthMethodPassword),
		attribute.String(labelResult, result),
	))
}
