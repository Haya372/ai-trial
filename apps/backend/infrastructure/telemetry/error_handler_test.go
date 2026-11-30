package telemetry_test

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/Haya372/ai-trial/backend/infrastructure/telemetry"
)

var errInvalidInstrument = errors.New("invalid instrument name")

func TestSlogErrorHandler_logsErrorLevelRecordWithError(t *testing.T) {
	inner := &captureHandler{}
	h := telemetry.NewSlogErrorHandler(slog.New(inner))

	h.Handle(errInvalidInstrument)

	if len(inner.records) != 1 {
		t.Fatalf("expected 1 log record, got %d", len(inner.records))
	}
	r := inner.records[0]
	if r.Level != slog.LevelError {
		t.Errorf("level: expected %v, got %v", slog.LevelError, r.Level)
	}
	if got := recordAttrs(r)["error"]; got != "invalid instrument name" {
		t.Errorf("error attr: expected %q, got %q", "invalid instrument name", got)
	}
}
