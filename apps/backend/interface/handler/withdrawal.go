package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	metricAccountWithdrawals = "account_withdrawals_total"
	opAccountWithdrawal      = "account withdrawal"
)

// WithdrawAccountExecutor is satisfied by authuc.WithdrawAccountCommand.
type WithdrawAccountExecutor interface {
	Execute(ctx context.Context, in authuc.WithdrawAccountInput) error
}

type WithdrawalHandler struct {
	withdraw WithdrawAccountExecutor
	counter  metric.Int64Counter
	logger   *slog.Logger
}

func NewWithdrawalHandler(w WithdrawAccountExecutor, mp metric.MeterProvider, logger *slog.Logger) *WithdrawalHandler {
	counter, err := mp.Meter("withdrawal").Int64Counter(metricAccountWithdrawals,
		metric.WithDescription("Total account withdrawal attempts"))
	if err != nil {
		otel.Handle(err)
	}
	return &WithdrawalHandler{withdraw: w, counter: counter, logger: logger}
}

// WithdrawAccount does not count its own 401, so that the metric matches the
// 401s RequireAuth answers before the handler runs, which it never sees
// (SPEC-014 defines no 401 result for account_withdrawals_total).
func (h *WithdrawalHandler) WithdrawAccount(w http.ResponseWriter, r *http.Request) {
	u, okUser := r.Context().Value(ctxkey.User).(user.User)
	sess, okSession := r.Context().Value(ctxkey.Session).(session.Session)
	if !okUser || !okSession {
		h.logger.Warn("unauthorized "+opAccountWithdrawal, "path", route.Pattern(r))
		writeReauthUnauthorized(w)
		return
	}

	err := h.withdraw.Execute(r.Context(), authuc.WithdrawAccountInput{User: u, Session: sess})
	switch {
	case err == nil:
		h.count(r.Context(), "withdrawn")
		clearSessionCookie(w)
		w.WriteHeader(http.StatusNoContent)

	case errors.Is(err, authuc.ErrReauthRequired):
		h.count(r.Context(), "reauth_required")
		writeReauthRequired(w)

	case errors.Is(err, session.ErrSessionNotFound):
		writeSignedOut(w, r, h.logger, u, opAccountWithdrawal, err)

	default:
		// No Set-Cookie: nothing was committed, so the account and the session
		// are kept (SPEC-014).
		h.count(r.Context(), "error_internal")
		h.logger.Error("failed to withdraw account", "error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

func (h *WithdrawalHandler) count(ctx context.Context, result string) {
	h.counter.Add(ctx, 1, metric.WithAttributes(attribute.String(labelResult, result)))
}
