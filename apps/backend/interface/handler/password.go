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
	metricPasswordChanges = "password_changes_total"
	metricPasswordSetups  = "password_setups_total"

	errCodeReauthRequired = "REAUTH_REQUIRED"

	msgPasswordAlreadySet = "Account already has a password"
	msgReauthRequired     = "Reauthentication required"

	opPasswordChange = "password change"
	opPasswordSetup  = "password setup"
)

// ChangePasswordExecutor is satisfied by authuc.ChangePasswordCommand.
type ChangePasswordExecutor interface {
	Execute(ctx context.Context, in authuc.ChangePasswordInput) error
}

// SetupPasswordExecutor is satisfied by authuc.SetupPasswordCommand.
type SetupPasswordExecutor interface {
	Execute(ctx context.Context, in authuc.SetupPasswordInput) error
}

type PasswordHandler struct {
	change        ChangePasswordExecutor
	setup         SetupPasswordExecutor
	changeCounter metric.Int64Counter
	setupCounter  metric.Int64Counter
	logger        *slog.Logger
}

func NewPasswordHandler(
	c ChangePasswordExecutor, s SetupPasswordExecutor, mp metric.MeterProvider, logger *slog.Logger,
) *PasswordHandler {
	meter := mp.Meter("password")
	changeCounter, err := meter.Int64Counter(metricPasswordChanges,
		metric.WithDescription("Total password change attempts"))
	if err != nil {
		otel.Handle(err)
	}
	setupCounter, err := meter.Int64Counter(metricPasswordSetups,
		metric.WithDescription("Total password setup attempts"))
	if err != nil {
		otel.Handle(err)
	}
	return &PasswordHandler{
		change: c, setup: s, changeCounter: changeCounter, setupCounter: setupCounter, logger: logger,
	}
}

// ChangePassword handles POST /auth/me/password. It does not count a 401,
// like one RequireAuth answers before the handler runs.
func (h *PasswordHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var body api.ChangePasswordJSONRequestBody
	u, sess, ok := readSessionRequest(w, r, h.logger, opPasswordChange, &body, h.countChange)
	if !ok {
		return
	}

	err := h.change.Execute(r.Context(), authuc.ChangePasswordInput{
		User: u, Session: sess, CurrentPassword: body.CurrentPassword, NewPassword: body.NewPassword,
	})
	if err != nil {
		h.writeChangeError(w, r, u, err)
		return
	}
	h.countChange(r.Context(), "changed")
	w.WriteHeader(http.StatusNoContent)
}

// SetupPassword handles POST /auth/me/password-setup. It does not count a
// 401, like one RequireAuth answers before the handler runs.
func (h *PasswordHandler) SetupPassword(w http.ResponseWriter, r *http.Request) {
	var body api.SetupPasswordJSONRequestBody
	u, sess, ok := readSessionRequest(w, r, h.logger, opPasswordSetup, &body, h.countSetup)
	if !ok {
		return
	}

	err := h.setup.Execute(r.Context(), authuc.SetupPasswordInput{
		User: u, Session: sess, NewPassword: body.NewPassword,
	})
	if err != nil {
		h.writeSetupError(w, r, u, err)
		return
	}
	h.countSetup(r.Context(), "set")
	w.WriteHeader(http.StatusNoContent)
}

func (h *PasswordHandler) writeChangeError(w http.ResponseWriter, r *http.Request, u user.User, err error) {
	var ve *domain.ValidationError

	switch {
	case errors.As(err, &ve):
		h.countChange(r.Context(), "error_validation")
		writeValidationError(w, ve)

	case errors.Is(err, user.ErrPasswordMismatch):
		h.countChange(r.Context(), "password_mismatch")
		h.writeCurrentPasswordMismatch(w, r, u, user.CodePasswordMismatch)

	case errors.Is(err, authuc.ErrAccountLocked):
		h.countChange(r.Context(), "locked")
		h.writeCurrentPasswordMismatch(w, r, u, authuc.CodeAccountLocked)

	case errors.Is(err, user.ErrPasswordNotSet):
		h.countChange(r.Context(), "password_not_set")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgNoPasswordSet,
			[]response.ErrorDetail{{Code: user.CodePasswordNotSet, Message: msgNoPasswordSet}})

	case errors.Is(err, user.ErrUserNotFound), errors.Is(err, session.ErrSessionNotFound):
		writeSignedOut(w, r, h.logger, u, opPasswordChange, err)

	default:
		h.countChange(r.Context(), "error_internal")
		h.logger.Error("failed to change password", "error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

// writeCurrentPasswordMismatch also answers a locked account, so that the
// response does not reveal the lock (SPEC-014).
func (h *PasswordHandler) writeCurrentPasswordMismatch(
	w http.ResponseWriter, r *http.Request, u user.User, reason string,
) {
	h.logger.Warn("password change failed", "user_id", u.ID(), "reason", reason, "path", route.Pattern(r))
	response.WriteValidationError(w, []response.ErrorDetail{{
		Field: "currentPassword", Code: user.CodePasswordMismatch, Message: msgPasswordIncorrect,
	}})
}

func (h *PasswordHandler) writeSetupError(w http.ResponseWriter, r *http.Request, u user.User, err error) {
	var ve *domain.ValidationError

	switch {
	case errors.As(err, &ve):
		h.countSetup(r.Context(), "error_validation")
		writeValidationError(w, ve)

	case errors.Is(err, authuc.ErrReauthRequired):
		h.countSetup(r.Context(), "reauth_required")
		writeReauthRequired(w)

	case errors.Is(err, user.ErrPasswordAlreadySet):
		h.countSetup(r.Context(), "already_set")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgPasswordAlreadySet,
			[]response.ErrorDetail{{Code: user.CodePasswordAlreadySet, Message: msgPasswordAlreadySet}})

	case errors.Is(err, user.ErrUserNotFound), errors.Is(err, session.ErrSessionNotFound):
		writeSignedOut(w, r, h.logger, u, opPasswordSetup, err)

	default:
		h.countSetup(r.Context(), "error_internal")
		h.logger.Error("failed to set up password", "error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

// writeSignedOut answers a user who withdrew or logged out after RequireAuth
// resolved the session. err wraps user.ErrUserNotFound or
// session.ErrSessionNotFound.
func writeSignedOut(
	w http.ResponseWriter, r *http.Request, logger *slog.Logger, u user.User, op string, err error,
) {
	reason := session.CodeSessionNotFound
	if errors.Is(err, user.ErrUserNotFound) {
		reason = user.CodeUserNotFound
	}
	logger.Warn("unauthorized "+op, "user_id", u.ID(), "reason", reason, "path", route.Pattern(r))
	writeReauthUnauthorized(w)
}

func (h *PasswordHandler) countChange(ctx context.Context, result string) {
	h.changeCounter.Add(ctx, 1, metric.WithAttributes(attribute.String(labelResult, result)))
}

func (h *PasswordHandler) countSetup(ctx context.Context, result string) {
	h.setupCounter.Add(ctx, 1, metric.WithAttributes(attribute.String(labelResult, result)))
}

// readSessionRequest reads the session RequireAuth resolved and decodes the
// body into body. It answers the request itself and returns false when either
// is missing, counting only the undecodable body, like a 401 that RequireAuth
// answers before the handler runs is not counted.
func readSessionRequest(
	w http.ResponseWriter, r *http.Request, logger *slog.Logger, op string, body any,
	count func(context.Context, string),
) (user.User, session.Session, bool) {
	u, okUser := r.Context().Value(ctxkey.User).(user.User)
	sess, okSession := r.Context().Value(ctxkey.Session).(session.Session)
	if !okUser || !okSession {
		logger.Warn("unauthorized "+op, "path", route.Pattern(r))
		writeReauthUnauthorized(w)
		return nil, nil, false
	}
	if err := json.NewDecoder(r.Body).Decode(body); err != nil {
		count(r.Context(), "error_validation")
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return nil, nil, false
	}
	return u, sess, true
}

// writeReauthRequired is shared by every operation that needs a recent
// reauthentication (SPEC-014).
func writeReauthRequired(w http.ResponseWriter) {
	response.WriteError(w, http.StatusForbidden, errCodeReauthRequired, msgReauthRequired)
}
