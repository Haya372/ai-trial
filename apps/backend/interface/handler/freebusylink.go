package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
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

// DeleteFreeBusyLinkExecutor is satisfied by freebusylinkuc.DeleteLinkCommand.
type DeleteFreeBusyLinkExecutor interface {
	Execute(ctx context.Context, userID, id uuid.UUID) error
}

type FreeBusyLinkHandler struct {
	listLinks  ListFreeBusyLinksExecutor
	deleteLink DeleteFreeBusyLinkExecutor
	logger     *slog.Logger
}

func NewFreeBusyLinkHandler(
	l ListFreeBusyLinksExecutor, d DeleteFreeBusyLinkExecutor, logger *slog.Logger,
) *FreeBusyLinkHandler {
	return &FreeBusyLinkHandler{listLinks: l, deleteLink: d, logger: logger}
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

// DeleteFreeBusyLink handles DELETE /free-busy-links/{id}.
func (h *FreeBusyLinkHandler) DeleteFreeBusyLink(w http.ResponseWriter, r *http.Request) {
	u, ok := r.Context().Value(ctxkey.User).(user.User)
	if !ok || u == nil {
		h.logger.Warn("unauthorized access to DELETE /free-busy-links/{id}", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid free/busy link id")
		return
	}

	if err := h.deleteLink.Execute(r.Context(), u.ID(), id); err != nil {
		// A missing link and another user's link share the same 404 so the
		// response never reveals someone else's link (SPEC-015).
		writeDomainError(w, r, h.logger, err, map[string]domainErrorResponse{
			freebusylink.CodeFreeBusyLinkNotFound: {
				status: http.StatusNotFound, code: errCodeNotFound, message: "Free/busy link not found",
			},
		})
		return
	}

	w.WriteHeader(http.StatusNoContent)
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
