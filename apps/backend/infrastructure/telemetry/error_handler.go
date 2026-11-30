package telemetry

import (
	"log/slog"

	"go.opentelemetry.io/otel"
)

// SlogErrorHandler is an otel.ErrorHandler that writes OpenTelemetry errors
// to a slog.Logger, so they are structured and searchable like other logs.
type SlogErrorHandler struct {
	logger *slog.Logger
}

var _ otel.ErrorHandler = (*SlogErrorHandler)(nil)

// NewSlogErrorHandler returns an otel.ErrorHandler that logs to logger.
func NewSlogErrorHandler(logger *slog.Logger) *SlogErrorHandler {
	return &SlogErrorHandler{logger: logger}
}

// Handle logs err at error level.
func (h *SlogErrorHandler) Handle(err error) {
	h.logger.Error("opentelemetry error", slog.Any("error", err))
}
