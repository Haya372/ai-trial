package worker_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	en "github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/interface/worker"
	enuc "github.com/Haya372/ai-trial/backend/usecase/emailnotification"
)

const kindPasswordResetWorkerTest = "password_reset"

// fakeExecutor lets tests control what Execute returns.
type fakeExecutor struct {
	results []enuc.DeliveryResult
	errors  []error
	calls   int
}

func (f *fakeExecutor) Execute(_ context.Context) (enuc.DeliveryResult, error) {
	i := f.calls
	f.calls++
	if i < len(f.errors) && f.errors[i] != nil {
		return enuc.DeliveryResult{}, f.errors[i]
	}
	if i < len(f.results) {
		return f.results[i], nil
	}
	return enuc.DeliveryResult{Outcome: enuc.OutcomeNone}, nil
}

func newTestWorker(
	t *testing.T, exec worker.Executor,
) (*worker.EmailSenderWorker, *tracetest.InMemoryExporter, *sdkmetric.ManualReader) {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)

	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })

	w := worker.NewEmailSenderWorker(worker.EmailSenderWorkerParams{
		Executor:       exec,
		Logger:         logger,
		TracerProvider: tp,
		MeterProvider:  mp,
		PollInterval:   time.Millisecond, // very short for tests
	})
	return w, exp, reader
}

func TestEmailSenderWorker_Run_StopsWhenContextCancelled(t *testing.T) {
	exec := &fakeExecutor{}
	w, _, _ := newTestWorker(t, exec)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	done := make(chan struct{})
	go func() {
		w.Run(ctx)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop within 1s after context cancellation")
	}
}

func TestEmailSenderWorker_Run_WaitsOnNone(t *testing.T) {
	// Return None twice, then cancel context.
	// Worker should sleep PollInterval between iterations.
	exec := &fakeExecutor{
		results: []enuc.DeliveryResult{
			{Outcome: enuc.OutcomeNone},
			{Outcome: enuc.OutcomeNone},
		},
	}
	w, _, _ := newTestWorker(t, exec)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	w.Run(ctx)
	// Should have polled at least twice (but not stacked calls).
	if exec.calls < 2 {
		t.Errorf("expected at least 2 Execute calls, got %d", exec.calls)
	}
}

func TestEmailSenderWorker_Run_RecordsSentDuration(t *testing.T) {
	notifID := uuid.New()
	now := time.Now()
	exec := &fakeExecutor{
		results: []enuc.DeliveryResult{
			{
				Outcome:        enuc.OutcomeSent,
				NotificationID: notifID,
				UserID:         uuid.New(),
				Kind:           kindPasswordResetWorkerTest,
				RequestedAt:    now.Add(-2 * time.Second),
				SentAt:         now,
			},
			// None to stop the loop promptly.
			{Outcome: enuc.OutcomeNone},
		},
	}
	w, _, reader := newTestWorker(t, exec)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	w.Run(ctx)

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}

	found := findHistogram(rm, "email_notification_delivery_duration_seconds")
	if found == nil {
		t.Fatal("email_notification_delivery_duration_seconds metric not found")
	}
	if found.Count == 0 {
		t.Error("expected at least one delivery duration observation")
	}
}

func TestEmailSenderWorker_Run_IncrementsFailedCounter(t *testing.T) {
	exec := &fakeExecutor{
		results: []enuc.DeliveryResult{
			{
				Outcome:        enuc.OutcomeFailed,
				NotificationID: uuid.New(),
				UserID:         uuid.New(),
				Kind:           kindPasswordResetWorkerTest,
				FailureCode:    en.FailureInvalidRecord,
			},
			{Outcome: enuc.OutcomeNone},
		},
	}
	w, _, reader := newTestWorker(t, exec)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	w.Run(ctx)

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}

	found := findCounter(rm, "email_notifications_failed_total")
	if found == nil {
		t.Fatal("email_notifications_failed_total metric not found")
	}
	if found.Value == 0 {
		t.Error("expected counter > 0 after a failed delivery")
	}
}

func TestEmailSenderWorker_Run_CreatesSpanPerDelivery(t *testing.T) {
	notifID := uuid.New()
	exec := &fakeExecutor{
		results: []enuc.DeliveryResult{
			{
				Outcome:        enuc.OutcomeSent,
				NotificationID: notifID,
				UserID:         uuid.New(),
				Kind:           kindPasswordResetWorkerTest,
				RequestedAt:    time.Now().Add(-time.Second),
				SentAt:         time.Now(),
			},
			{Outcome: enuc.OutcomeNone},
		},
	}
	w, exp, _ := newTestWorker(t, exec)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	w.Run(ctx)

	spans := exp.GetSpans()
	if len(spans) == 0 {
		t.Fatal("expected at least one span")
	}
	found := false
	for _, s := range spans {
		if s.Name == "email.deliver" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected span named 'email.deliver', got %v", spans)
	}
}

// findHistogram finds a histogram data point by metric name in ResourceMetrics.
func findHistogram(rm metricdata.ResourceMetrics, name string) *metricdata.HistogramDataPoint[float64] {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				if h, ok := m.Data.(metricdata.Histogram[float64]); ok && len(h.DataPoints) > 0 {
					return &h.DataPoints[0]
				}
			}
		}
	}
	return nil
}

// findCounter finds a sum (counter) data point by metric name.
func findCounter(rm metricdata.ResourceMetrics, name string) *metricdata.DataPoint[int64] {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				if s, ok := m.Data.(metricdata.Sum[int64]); ok && len(s.DataPoints) > 0 {
					return &s.DataPoints[0]
				}
			}
		}
	}
	return nil
}
