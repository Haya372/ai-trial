package worker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/codes"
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
		var result enuc.DeliveryResult
		if i < len(f.results) {
			result = f.results[i]
		}
		return result, f.errors[i]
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
	return newTestWorkerWithLogger(t, exec, slog.New(slog.DiscardHandler))
}

// newTestWorkerWithLogs returns a worker whose JSON log lines go to the
// returned buffer. Read it only after Run returns.
func newTestWorkerWithLogs(t *testing.T, exec worker.Executor) (*worker.EmailSenderWorker, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	w, _, _ := newTestWorkerWithLogger(t, exec, slog.New(slog.NewJSONHandler(&buf, nil)))
	return w, &buf
}

// logLines decodes each JSON log line in buf.
func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		lines = append(lines, m)
	}
	return lines
}

// findLog returns the first log line with msg, or nil.
func findLog(lines []map[string]any, msg string) map[string]any {
	for _, l := range lines {
		if l["msg"] == msg {
			return l
		}
	}
	return nil
}

func newTestWorkerWithLogger(
	t *testing.T, exec worker.Executor, logger *slog.Logger,
) (*worker.EmailSenderWorker, *tracetest.InMemoryExporter, *sdkmetric.ManualReader) {
	t.Helper()

	exp := tracetest.NewInMemoryExporter()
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

var errRecordResult = errors.New("record result: timeout")

func TestEmailSenderWorker_Run_LogsNotificationOfAFailedDelivery(t *testing.T) {
	notifID, userID := uuid.New(), uuid.New()
	exec := &fakeExecutor{
		results: []enuc.DeliveryResult{{NotificationID: notifID, UserID: userID}},
		errors:  []error{errRecordResult},
	}
	w, buf := newTestWorkerWithLogs(t, exec)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	w.Run(ctx)

	l := findLog(logLines(t, buf), "email delivery error")
	if l == nil {
		t.Fatal("email delivery error log not found")
	}
	if l["notification_id"] != notifID.String() || l["user_id"] != userID.String() {
		t.Errorf("log = %v, want notification_id %s and user_id %s", l, notifID, userID)
	}
}

func TestEmailSenderWorker_Run_LogsErrorWithoutNotificationBeforeClaim(t *testing.T) {
	exec := &fakeExecutor{errors: []error{errRecordResult}}
	w, buf := newTestWorkerWithLogs(t, exec)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	w.Run(ctx)

	l := findLog(logLines(t, buf), "email delivery error")
	if l == nil {
		t.Fatal("email delivery error log not found")
	}
	if _, ok := l["notification_id"]; ok {
		t.Errorf("log = %v, want no notification_id before a claim", l)
	}
}

func TestEmailSenderWorker_Run_LogsOutcomes(t *testing.T) {
	notifID, userID := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name   string
		result enuc.DeliveryResult
		msg    string
		level  string
		want   map[string]any
	}{
		{
			name: "retry scheduled",
			result: enuc.DeliveryResult{
				Outcome: enuc.OutcomeRetryScheduled, NotificationID: notifID, UserID: userID,
				Kind: kindPasswordResetWorkerTest, FailureCode: en.FailureRateLimited,
			},
			msg:   "email notification retry scheduled",
			level: "WARN",
			want: map[string]any{
				"notification_id": notifID.String(), "user_id": userID.String(),
				"kind": kindPasswordResetWorkerTest, "failure_code": string(en.FailureRateLimited),
			},
		},
		{
			name: "sent",
			result: enuc.DeliveryResult{
				Outcome: enuc.OutcomeSent, NotificationID: notifID, UserID: userID,
				Kind: kindPasswordResetWorkerTest, RequestedAt: time.Now().Add(-time.Second), SentAt: time.Now(),
			},
			msg:   "email notification sent",
			level: "INFO",
			want: map[string]any{
				"notification_id": notifID.String(), "user_id": userID.String(), "kind": kindPasswordResetWorkerTest,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, buf := newTestWorkerWithLogs(t, &fakeExecutor{results: []enuc.DeliveryResult{tc.result}})

			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			w.Run(ctx)

			l := findLog(logLines(t, buf), tc.msg)
			if l == nil {
				t.Fatalf("log %q not found", tc.msg)
			}
			if l["level"] != tc.level {
				t.Errorf("level = %v, want %s", l["level"], tc.level)
			}
			for k, v := range tc.want {
				if l[k] != v {
					t.Errorf("%s = %v, want %v", k, l[k], v)
				}
			}
		})
	}
}

func TestEmailSenderWorker_Run_MarksSpanOfAFailure(t *testing.T) {
	for _, tc := range []struct {
		name       string
		exec       *fakeExecutor
		wantStatus codes.Code
		wantDesc   string
		wantEvent  bool
	}{
		{
			name:       "execute error",
			exec:       &fakeExecutor{errors: []error{errRecordResult}},
			wantStatus: codes.Error,
			wantDesc:   errRecordResult.Error(),
			wantEvent:  true,
		},
		{
			name: "failed permanently",
			exec: &fakeExecutor{results: []enuc.DeliveryResult{{
				Outcome: enuc.OutcomeFailed, NotificationID: uuid.New(), UserID: uuid.New(),
				Kind: kindPasswordResetWorkerTest, FailureCode: en.FailureRecipientRejected,
			}}},
			wantStatus: codes.Error,
			wantDesc:   string(en.FailureRecipientRejected),
		},
		{
			name: "retry scheduled",
			exec: &fakeExecutor{results: []enuc.DeliveryResult{{
				Outcome: enuc.OutcomeRetryScheduled, NotificationID: uuid.New(), UserID: uuid.New(),
				Kind: kindPasswordResetWorkerTest, FailureCode: en.FailureTimeout,
			}}},
			wantStatus: codes.Unset,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, exp, _ := newTestWorker(t, tc.exec)

			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			w.Run(ctx)

			spans := exp.GetSpans()
			if len(spans) == 0 {
				t.Fatal("no span recorded")
			}
			first := spans[0]
			if first.Status.Code != tc.wantStatus || first.Status.Description != tc.wantDesc {
				t.Errorf("status = %+v, want %v %q", first.Status, tc.wantStatus, tc.wantDesc)
			}
			if got := len(first.Events) > 0; got != tc.wantEvent {
				t.Errorf("has error event = %v, want %v", got, tc.wantEvent)
			}
		})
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
