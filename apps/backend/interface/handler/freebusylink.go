package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
)

// ListFreeBusyLinksExecutor is satisfied by freebusylinkuc.ListLinksQuery.
type ListFreeBusyLinksExecutor interface {
	Execute(ctx context.Context, userID uuid.UUID) ([]freebusylinkuc.LinkReadModel, error)
}

type FreeBusyLinkHandler struct {
	listLinks ListFreeBusyLinksExecutor
	logger    *slog.Logger
}

func NewFreeBusyLinkHandler(l ListFreeBusyLinksExecutor, logger *slog.Logger) *FreeBusyLinkHandler {
	return &FreeBusyLinkHandler{listLinks: l, logger: logger}
}

// ListFreeBusyLinks handles GET /free-busy-links.
func (h *FreeBusyLinkHandler) ListFreeBusyLinks(w http.ResponseWriter, r *http.Request) {
	u, ok := r.Context().Value(ctxkey.User).(user.User)
	if !ok || u == nil {
		h.logger.Warn("unauthorized access to GET /free-busy-links", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
		return
	}

	links, err := h.listLinks.Execute(r.Context(), u.ID())
	if err != nil {
		h.logger.Error("failed to list free busy links", "error", err, "userID", u.ID())
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}

	resp := api.FreeBusyLinksListResponse{Links: make([]api.FreeBusyLinkSummary, len(links))}
	for i, l := range links {
		resp.Links[i] = freeBusyLinkSummaryOf(l)
	}

	out, err := json.Marshal(resp)
	if err != nil {
		h.logger.Error("failed to marshal list free busy links response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

func freeBusyLinkSummaryOf(l freebusylinkuc.LinkReadModel) api.FreeBusyLinkSummary {
	return api.FreeBusyLinkSummary{
		Id:            l.ID,
		RecipientNote: l.RecipientNote,
		StartDate:     l.StartDate.String(),
		EndDate:       l.EndDate.String(),
		Weekdays:      l.Weekdays,
		StartMinute:   l.StartMinute,
		EndMinute:     l.EndMinute,
		Timezone:      l.Timezone,
		ExpiresAt:     l.ExpiresAt.UTC(),
		CreatedAt:     l.CreatedAt.UTC(),
	}
}
