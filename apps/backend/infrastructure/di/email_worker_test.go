package di_test

import (
	"context"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	sdktracetest "go.opentelemetry.io/otel/sdk/trace/tracetest"

	en "github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/infrastructure/di"
	"github.com/Haya372/ai-trial/backend/interface/worker"
	enuc "github.com/Haya372/ai-trial/backend/usecase/emailnotification"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

func newDepsForTest(t *testing.T) di.EmailWorkerDeps {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	exp := sdktracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	t.Cleanup(func() {
		if err := tp.Shutdown(context.Background()); err != nil {
			t.Errorf("tp.Shutdown: %v", err)
		}
	})

	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() {
		if err := mp.Shutdown(context.Background()); err != nil {
			t.Errorf("mp.Shutdown: %v", err)
		}
	})

	return di.EmailWorkerDeps{
		Registry:       en.NewTemplateRegistry(nil),
		Tx:             &testutil.StubTxManager{},
		Clock:          testutil.FixedClock{},
		Logger:         logger,
		TracerProvider: tp,
		MeterProvider:  noop.NewMeterProvider(),
	}
}

func TestBuildEmailSenderWorker_ReturnsNilWhenDisabled(t *testing.T) {
	t.Setenv("EMAIL_SENDER_WORKER_ENABLED", "")
	deps := newDepsForTest(t)

	w, err := di.BuildEmailSenderWorker(nil, deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if w != nil {
		t.Errorf("expected nil worker when disabled, got %v", w)
	}
}

func TestBuildEmailSenderWorker_ErrorWhenEnabledWithoutTransport(t *testing.T) {
	t.Setenv("EMAIL_SENDER_WORKER_ENABLED", "true")
	t.Setenv("EMAIL_FROM_NAME", "Test Service")
	t.Setenv("EMAIL_FROM_ADDRESS", "noreply@example.com")
	deps := newDepsForTest(t)

	_, err := di.BuildEmailSenderWorker(nil, deps)
	if err == nil {
		t.Fatal("expected error when enabled without transport, got nil")
	}
}

func TestBuildEmailSenderWorker_ErrorWhenEnabledWithoutFromEnv(t *testing.T) {
	t.Setenv("EMAIL_SENDER_WORKER_ENABLED", "true")
	t.Setenv("EMAIL_FROM_NAME", "")
	t.Setenv("EMAIL_FROM_ADDRESS", "")
	deps := newDepsForTest(t)

	_, err := di.BuildEmailSenderWorker(nil, deps)
	if err == nil {
		t.Fatal("expected error when enabled without from env vars, got nil")
	}
}

// Compile-time interface checks.
var _ *worker.EmailSenderWorker = (*worker.EmailSenderWorker)(nil)
var _ worker.Executor = (*enuc.DeliverNextEmailCommand)(nil)
