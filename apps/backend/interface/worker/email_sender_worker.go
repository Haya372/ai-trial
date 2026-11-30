package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	enuc "github.com/Haya372/ai-trial/backend/usecase/emailnotification"
)

const (
	defaultPollInterval = time.Second
	workerTracerName    = "github.com/Haya372/ai-trial/backend/interface/worker"
	workerMeterName     = "github.com/Haya372/ai-trial/backend/interface/worker"
)

// Executor is the interface the worker uses to process one notification.
type Executor interface {
	Execute(ctx context.Context) (enuc.DeliveryResult, error)
}

// EmailSenderWorkerParams groups all dependencies for NewEmailSenderWorker.
// PollInterval defaults to 1 s when zero.
type EmailSenderWorkerParams struct {
	Executor       Executor
	Logger         *slog.Logger
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider
	PollInterval   time.Duration
}

// EmailSenderWorker polls for pending email notifications and processes them
// one at a time until ctx is cancelled (design doc: interface/worker layer).
type EmailSenderWorker struct {
	executor     Executor
	logger       *slog.Logger
	tracer       trace.Tracer
	failedTotal  metric.Int64Counter
	deliveryDur  metric.Float64Histogram
	pollInterval time.Duration
}

// NewEmailSenderWorker constructs a worker from the given parameters.
func NewEmailSenderWorker(p EmailSenderWorkerParams) *EmailSenderWorker {
	if p.PollInterval == 0 {
		p.PollInterval = defaultPollInterval
	}
	tracer := p.TracerProvider.Tracer(workerTracerName)
	meter := p.MeterProvider.Meter(workerMeterName)

	failedTotal, errFailed := meter.Int64Counter(
		"email_notifications_failed_total",
		metric.WithDescription("Total permanent email notification failures"),
	)
	deliveryDur, errDelivery := meter.Float64Histogram(
		"email_notification_delivery_duration_seconds",
		metric.WithDescription("Time from request to delivery"),
		metric.WithUnit("s"),
	)
	// An instrument is still usable when returned with an error (the SDK may
	// keep recording under the rejected name), so report the error and keep
	// delivering.
	if err := errors.Join(errFailed, errDelivery); err != nil {
		otel.Handle(err)
	}

	return &EmailSenderWorker{
		executor:     p.Executor,
		logger:       p.Logger,
		tracer:       tracer,
		failedTotal:  failedTotal,
		deliveryDur:  deliveryDur,
		pollInterval: p.PollInterval,
	}
}

// Run polls for pending notifications until ctx is cancelled.
// It processes one notification per iteration without sleeping when work was
// done; it sleeps PollInterval when no work was due or an error occurred.
func (w *EmailSenderWorker) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		idle := w.tick(ctx)
		if idle {
			select {
			case <-ctx.Done():
				return
			case <-time.After(w.pollInterval):
			}
		}
	}
}

// tick processes one notification and returns true when the worker should wait
// before the next attempt.
func (w *EmailSenderWorker) tick(ctx context.Context) bool {
	spanCtx, span := w.tracer.Start(ctx, "email.deliver")
	defer span.End()

	result, err := w.executor.Execute(spanCtx)
	if err != nil {
		// Errors from the use case carry IDs, never the recipient or params.
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		if result.NotificationID == uuid.Nil {
			w.logger.Error("email delivery error", "error", err)
		} else {
			w.logger.Error("email delivery error",
				"notification_id", result.NotificationID, "user_id", result.UserID, "error", err)
		}
		return true
	}

	switch result.Outcome {
	case enuc.OutcomeNone:
		return true

	case enuc.OutcomeSent:
		span.SetAttributes(attribute.String("notification_id", result.NotificationID.String()))
		w.logger.Info("email notification sent",
			"notification_id", result.NotificationID,
			"user_id", result.UserID,
			"kind", result.Kind,
		)
		dur := result.SentAt.Sub(result.RequestedAt).Seconds()
		w.deliveryDur.Record(spanCtx, dur,
			metric.WithAttributes(attribute.String("kind", result.Kind)),
		)

	case enuc.OutcomeFailed:
		span.SetAttributes(attribute.String("notification_id", result.NotificationID.String()))
		span.SetStatus(codes.Error, string(result.FailureCode))
		w.logger.Error("email notification failed permanently",
			"notification_id", result.NotificationID,
			"user_id", result.UserID,
			"kind", result.Kind,
			"failure_code", result.FailureCode,
		)
		w.failedTotal.Add(spanCtx, 1,
			metric.WithAttributes(
				attribute.String("kind", result.Kind),
				attribute.String("failure_code", string(result.FailureCode)),
			),
		)

	case enuc.OutcomeRetryScheduled:
		span.SetAttributes(attribute.String("notification_id", result.NotificationID.String()))
		w.logger.Warn("email notification retry scheduled",
			"notification_id", result.NotificationID,
			"user_id", result.UserID,
			"kind", result.Kind,
			"failure_code", result.FailureCode,
		)

	case enuc.OutcomeDiscarded:
		w.logger.Warn("email notification result discarded",
			"notification_id", result.NotificationID,
			"user_id", result.UserID,
		)
	}

	return false
}
