package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	eventuc "github.com/Haya372/ai-trial/backend/usecase/event"
)

// searchKeywordMaxLength is counted in code points, so the web form's
// maxLength=100 (UTF-16 code units) can never produce a TOO_LONG (SPEC-013).
const searchKeywordMaxLength = 100

// eventsSearchResponseBody is the JSON shape for GET /events/search.
type eventsSearchResponseBody struct {
	Events  []eventResponseBody `json:"events"`
	HasMore bool                `json:"hasMore"`
}

// SearchEventsExecutor is satisfied by eventuc.SearchEventsQuery.
type SearchEventsExecutor interface {
	Execute(ctx context.Context, userID uuid.UUID, in eventuc.SearchEventsInput) (eventuc.SearchResult, error)
}

type EventSearchHandler struct {
	searchEvents SearchEventsExecutor
	logger       *slog.Logger
}

func NewEventSearchHandler(s SearchEventsExecutor, logger *slog.Logger) *EventSearchHandler {
	return &EventSearchHandler{searchEvents: s, logger: logger}
}

// SearchEvents handles GET /events/search.
func (h *EventSearchHandler) SearchEvents(w http.ResponseWriter, r *http.Request) {
	u, ok := r.Context().Value(ctxkey.User).(user.User)
	if !ok || u == nil {
		h.logger.Warn("unauthorized access to GET /events/search", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
		return
	}

	in, details := parseSearchEventsQuery(r)
	if len(details) > 0 {
		response.WriteValidationError(w, details)
		return
	}

	result, err := h.searchEvents.Execute(r.Context(), u.ID(), in)
	if err != nil {
		h.logger.Error("failed to search events", "error", err, "userID", u.ID())
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}

	body, err := json.Marshal(eventsSearchResponseBody{
		Events:  toEventResponseBodies(result.Events),
		HasMore: result.HasMore,
	})
	if err != nil {
		h.logger.Error("failed to marshal search events response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

// parseSearchEventsQuery reports every invalid parameter at once so the
// client can fix them together.
func parseSearchEventsQuery(r *http.Request) (eventuc.SearchEventsInput, []response.ErrorDetail) {
	var in eventuc.SearchEventsInput
	var details []response.ErrorDetail
	query := r.URL.Query()

	in.Keyword = strings.TrimSpace(query.Get("q"))
	switch n := utf8.RuneCountInString(in.Keyword); {
	// PostgreSQL rejects invalid UTF-8 and NUL in a text parameter, which
	// would otherwise surface as a 500 from the query.
	case !utf8.ValidString(in.Keyword) || strings.ContainsRune(in.Keyword, 0):
		details = append(details, response.ErrorDetail{
			Field: "q", Code: detailCodeInvalidFormat, Message: "q must be valid UTF-8 without NUL characters",
		})
	case n == 0:
		details = append(details, response.ErrorDetail{Field: "q", Code: "REQUIRED", Message: "q is required"})
	case n > searchKeywordMaxLength:
		details = append(details, response.ErrorDetail{
			Field: "q", Code: "TOO_LONG", Message: "q must be at most 100 characters",
		})
	}

	todayStartAt := query.Get("todayStartAt")
	if todayStartAt == "" {
		details = append(details, response.ErrorDetail{
			Field: "todayStartAt", Code: "REQUIRED", Message: "todayStartAt is required",
		})
	} else if t, err := parseUTCDateTime(todayStartAt); err != nil {
		details = append(details, response.ErrorDetail{
			Field: "todayStartAt", Code: detailCodeInvalidFormat, Message: "Datetime must be RFC 3339 in UTC ending with Z",
		})
	} else {
		in.TodayStartAt = t
	}

	return in, details
}
