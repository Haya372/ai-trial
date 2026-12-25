package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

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

// IssueFreeBusyLinkExecutor is satisfied by freebusylinkuc.IssueLinkCommand.
type IssueFreeBusyLinkExecutor interface {
	Execute(
		ctx context.Context, userID uuid.UUID, in freebusylinkuc.IssueLinkInput,
	) (*freebusylinkuc.IssueLinkResult, error)
}

type FreeBusyLinkHandler struct {
	listLinks  ListFreeBusyLinksExecutor
	deleteLink DeleteFreeBusyLinkExecutor
	issueLink  IssueFreeBusyLinkExecutor
	logger     *slog.Logger
}

func NewFreeBusyLinkHandler(
	l ListFreeBusyLinksExecutor, d DeleteFreeBusyLinkExecutor, i IssueFreeBusyLinkExecutor, logger *slog.Logger,
) *FreeBusyLinkHandler {
	return &FreeBusyLinkHandler{listLinks: l, deleteLink: d, issueLink: i, logger: logger}
}

// IssueFreeBusyLink handles POST /free-busy-links.
func (h *FreeBusyLinkHandler) IssueFreeBusyLink(w http.ResponseWriter, r *http.Request) {
	u, ok := r.Context().Value(ctxkey.User).(user.User)
	if !ok || u == nil {
		h.logger.Warn("unauthorized access to POST /free-busy-links", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
		return
	}

	in, err := decodeIssueFreeBusyLinkInput(r)
	if err != nil {
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	result, err := h.issueLink.Execute(r.Context(), u.ID(), in)
	if err != nil {
		writeDomainError(w, r, h.logger, err, nil)
		return
	}

	l := result.Link
	out, err := json.Marshal(api.FreeBusyLinkWithToken{
		Id:            l.ID(),
		Url:           "/free-busy/" + result.Token.String(),
		RecipientNote: l.RecipientNote().String(),
		StartDate:     l.StartDate().String(),
		EndDate:       l.EndDate().String(),
		Weekdays:      l.Weekdays().ISO(),
		StartMinute:   l.TimeWindow().StartMinute(),
		EndMinute:     l.TimeWindow().EndMinute(),
		Timezone:      l.Timezone().Name(),
		ExpiresAt:     l.ExpiresAt().UTC(),
		CreatedAt:     l.CreatedAt().UTC(),
	})
	if err != nil {
		h.logger.Error("failed to marshal issue free busy link response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(out)
}

// issueFreeBusyLinkBody uses pointers to tell a missing or null field from a
// zero value, since SPEC-015 rejects missing fields before any range check.
type issueFreeBusyLinkBody struct {
	RecipientNote *string `json:"recipientNote"`
	StartDate     *string `json:"startDate"`
	EndDate       *string `json:"endDate"`
	Weekdays      *[]int  `json:"weekdays"`
	StartMinute   *int    `json:"startMinute"`
	EndMinute     *int    `json:"endMinute"`
	Timezone      *string `json:"timezone"`
	ExpiresAt     *string `json:"expiresAt"`
}

var errIssueFreeBusyLinkFieldMissing = errors.New("required field is missing")

// decodeIssueFreeBusyLinkInput rejects a malformed body with an error that
// carries no field: SPEC-015 answers it with a 400 without details, unlike
// the out-of-range values the use case lists in details.
func decodeIssueFreeBusyLinkInput(r *http.Request) (freebusylinkuc.IssueLinkInput, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return freebusylinkuc.IssueLinkInput{}, err
	}
	// json.Unmarshal, unlike json.Decoder, rejects data after the object.
	var body issueFreeBusyLinkBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return freebusylinkuc.IssueLinkInput{}, err
	}
	if !body.hasRequiredFields() {
		return freebusylinkuc.IssueLinkInput{}, errIssueFreeBusyLinkFieldMissing
	}
	in := freebusylinkuc.IssueLinkInput{
		Weekdays:    *body.Weekdays,
		StartMinute: *body.StartMinute,
		EndMinute:   *body.EndMinute,
		Timezone:    *body.Timezone,
	}
	if body.RecipientNote != nil {
		in.RecipientNote = *body.RecipientNote
	}
	if in.StartDate, err = parseFreeBusyLocalDate(*body.StartDate); err != nil {
		return freebusylinkuc.IssueLinkInput{}, err
	}
	if in.EndDate, err = parseFreeBusyLocalDate(*body.EndDate); err != nil {
		return freebusylinkuc.IssueLinkInput{}, err
	}
	if in.ExpiresAt, err = parseUTCDateTime(*body.ExpiresAt); err != nil {
		return freebusylinkuc.IssueLinkInput{}, err
	}
	return in, nil
}

func (b issueFreeBusyLinkBody) hasRequiredFields() bool {
	return b.StartDate != nil && b.EndDate != nil && b.Weekdays != nil && b.StartMinute != nil &&
		b.EndMinute != nil && b.Timezone != nil && b.ExpiresAt != nil
}

// parseFreeBusyLocalDate also rejects a date missing from the calendar such
// as 2027-02-30, which time.Parse reports as out of range.
func parseFreeBusyLocalDate(s string) (freebusylink.LocalDate, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return freebusylink.LocalDate{}, err
	}
	return freebusylink.LocalDateOf(t), nil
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
