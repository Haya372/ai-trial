package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const (
	metricIdentityUnlinks = "identity_unlink_total"
	opUnlinkIdentity      = "identity unlink"

	msgPasswordRequired = "Set a password before unlinking the identity"
)

// UnlinkIdentityExecutor is satisfied by ssouc.UnlinkIdentityCommand.
type UnlinkIdentityExecutor interface {
	Execute(ctx context.Context, in ssouc.UnlinkIdentityInput) error
}

type IdentityHandler struct {
	unlink    UnlinkIdentityExecutor
	providers IdentityProviderLookup
	counter   metric.Int64Counter
	logger    *slog.Logger
}

func NewIdentityHandler(
	unlink UnlinkIdentityExecutor, providers IdentityProviderLookup, mp metric.MeterProvider, logger *slog.Logger,
) *IdentityHandler {
	counter, err := mp.Meter("identity").Int64Counter(metricIdentityUnlinks,
		metric.WithDescription("Total identity unlink requests"))
	if err != nil {
		otel.Handle(err)
	}
	return &IdentityHandler{unlink: unlink, providers: providers, counter: counter, logger: logger}
}

// UnlinkIdentity handles DELETE /auth/me/identities/{provider}. It does not
// count a 401, like one RequireAuth answers before the handler runs.
func (h *IdentityHandler) UnlinkIdentity(w http.ResponseWriter, r *http.Request) {
	u, okUser := r.Context().Value(ctxkey.User).(user.User)
	sess, okSession := r.Context().Value(ctxkey.Session).(session.Session)
	if !okUser || !okSession {
		h.logger.Warn("unauthorized "+opUnlinkIdentity, "path", route.Pattern(r))
		writeReauthUnauthorized(w)
		return
	}
	provider := chi.URLParam(r, "provider")

	err := h.unlink.Execute(r.Context(), ssouc.UnlinkIdentityInput{User: u, Session: sess, Provider: provider})
	if err != nil {
		h.writeUnlinkError(w, r, u, provider, err)
		return
	}
	h.count(r.Context(), provider, "unlinked")
	w.WriteHeader(http.StatusNoContent)
}

func (h *IdentityHandler) writeUnlinkError(
	w http.ResponseWriter, r *http.Request, u user.User, provider string, err error,
) {
	switch {
	case errors.Is(err, authuc.ErrReauthRequired):
		h.count(r.Context(), provider, "reauth_required")
		writeReauthRequired(w)

	case errors.Is(err, ssouc.ErrUnknownIdentityProvider):
		h.count(r.Context(), provider, "error_validation")
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Unknown identity provider")

	case errors.Is(err, useridentity.ErrPasswordRequiredForUnlink):
		h.count(r.Context(), provider, "password_required")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgPasswordRequired,
			[]response.ErrorDetail{{Code: useridentity.CodePasswordRequired, Message: msgPasswordRequired}})

	case errors.Is(err, user.ErrUserNotFound), errors.Is(err, session.ErrSessionNotFound):
		writeSignedOut(w, r, h.logger, u, opUnlinkIdentity, err)

	default:
		h.count(r.Context(), provider, "error_internal")
		h.logger.Error("failed to unlink identity", "error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

// count labels an unregistered provider unknown, so arbitrary path values do
// not inflate the label's cardinality (SPEC-014).
func (h *IdentityHandler) count(ctx context.Context, provider, result string) {
	if !h.providers.Has(provider) {
		provider = providerUnknown
	}
	h.counter.Add(ctx, 1, metric.WithAttributes(
		attribute.String(labelProvider, provider), attribute.String(labelResult, result)))
}
