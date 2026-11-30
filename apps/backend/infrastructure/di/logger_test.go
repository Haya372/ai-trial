//nolint:testpackage // tests the unexported newLoggerTo wiring
package di

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
)

var errInvalidInstrument = errors.New("invalid instrument name")

// newLoggerTo installs the OTel global error handler, so errors passed to
// otel.Handle (e.g. invalid metric instruments) are written as structured
// slog JSON instead of OTel's default unstructured stderr logger.
func TestNewLoggerTo_routesOTelErrorsToJSONLog(t *testing.T) {
	prev := otel.GetErrorHandler()
	t.Cleanup(func() { otel.SetErrorHandler(prev) })

	var buf bytes.Buffer
	newLoggerTo(&buf)

	otel.Handle(errInvalidInstrument)

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("log output is not a single JSON line: %v (output %q)", err, buf.String())
	}
	if entry["level"] != "ERROR" {
		t.Errorf("level: expected %q, got %v", "ERROR", entry["level"])
	}
	if entry["error"] != "invalid instrument name" {
		t.Errorf("error: expected %q, got %v", "invalid instrument name", entry["error"])
	}
}
