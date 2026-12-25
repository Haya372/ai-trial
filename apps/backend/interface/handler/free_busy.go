package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
)

// ViewFreeBusyExecutor is satisfied by freebusylinkuc.ViewFreeBusyQuery.
type ViewFreeBusyExecutor interface {
	Execute(ctx context.Context, token freebusylink.Token) (freebusylinkuc.ViewFreeBusyOutput, error)
}

// FreeBusyHandler serves the viewer's side of free/busy sharing, apart from
// FreeBusyLinkHandler which serves the publisher's links.
type FreeBusyHandler struct {
	viewFreeBusy ViewFreeBusyExecutor
	logger       *slog.Logger
}

func NewFreeBusyHandler(v ViewFreeBusyExecutor, logger *slog.Logger) *FreeBusyHandler {
	return &FreeBusyHandler{viewFreeBusy: v, logger: logger}
}

// GetFreeBusy handles GET /free-busy/{token}.
func (h *FreeBusyHandler) GetFreeBusy(w http.ResponseWriter, r *http.Request) {
	if u, ok := r.Context().Value(ctxkey.User).(user.User); !ok || u == nil {
		h.logger.Warn("unauthorized access to GET /free-busy/{token}", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
		return
	}

	// The token's format is not checked: a malformed one matches no hash and
	// gets the same 404 as a missing link (SPEC-015).
	out, err := h.viewFreeBusy.Execute(r.Context(), freebusylink.NewToken(chi.URLParam(r, "token")))
	if err != nil {
		// Missing, disabled and deleted-publisher links share one 404 message
		// so the response doesn't tell them apart (SPEC-015).
		writeDomainError(w, r, h.logger, err, map[string]domainErrorResponse{
			freebusylink.CodeFreeBusyLinkNotFound: {
				status: http.StatusNotFound, code: errCodeNotFound, message: "Free/busy link not found",
			},
			freebusylink.CodeFreeBusyLinkExpired: {
				status: http.StatusGone, code: errCodeGone, message: "Free/busy link has expired",
			},
		})
		return
	}

	b, err := json.Marshal(freeBusyViewResponseOf(out))
	if err != nil {
		h.logger.Error("failed to marshal free busy view response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func freeBusyViewResponseOf(out freebusylinkuc.ViewFreeBusyOutput) api.FreeBusyViewResponse {
	days := make([]api.FreeBusyDay, len(out.Days))
	for i, d := range out.Days {
		slots := make([]api.FreeBusySlot, len(d.Slots))
		for j, s := range d.Slots {
			slots[j] = api.FreeBusySlot{
				StartAt: s.StartAt.UTC(),
				EndAt:   s.EndAt.UTC(),
				Status:  api.FreeBusySlotStatus(s.Status),
			}
		}
		days[i] = api.FreeBusyDay{Date: d.Date.String(), Slots: slots}
	}
	return api.FreeBusyViewResponse{
		PublisherDisplayName: out.PublisherDisplayName,
		Timezone:             out.Timezone,
		StartMinute:          out.StartMinute,
		EndMinute:            out.EndMinute,
		Days:                 days,
	}
}
