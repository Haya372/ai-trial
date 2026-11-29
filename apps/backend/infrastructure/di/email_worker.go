package di

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	en "github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/interface/worker"
	"github.com/Haya372/ai-trial/backend/usecase"
	enuc "github.com/Haya372/ai-trial/backend/usecase/emailnotification"
)

// errTransportNotConfigured is returned when the email sender worker is enabled
// but no EmailTransport implementation has been wired (expected until #465).
var errTransportNotConfigured = errors.New("email transport not configured")

// EmailWorkerDeps groups dependencies that BuildEmailSenderWorker needs
// and that are always present in the DI container.
type EmailWorkerDeps struct {
	Repo           en.Repository
	Registry       en.TemplateRegistry
	Tx             usecase.TransactionManager
	Clock          usecase.Clock
	Logger         *slog.Logger
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider
}

// BuildEmailSenderWorker constructs an EmailSenderWorker when
// EMAIL_SENDER_WORKER_ENABLED=true; it returns (nil, nil) when disabled.
//
// When enabled:
//   - EMAIL_FROM_NAME and EMAIL_FROM_ADDRESS must be non-empty.
//   - transport must be non-nil. The production transport arrives in #465;
//     until then enabling the worker is an intentional startup failure so
//     the service does not run silently without email delivery.
func BuildEmailSenderWorker(
	transport en.EmailTransport,
	deps EmailWorkerDeps,
) (*worker.EmailSenderWorker, error) {
	if os.Getenv("EMAIL_SENDER_WORKER_ENABLED") != "true" {
		return nil, nil
	}

	fromName := os.Getenv("EMAIL_FROM_NAME")
	fromAddr := os.Getenv("EMAIL_FROM_ADDRESS")
	sender, err := en.NewSender(fromName, fromAddr)
	if err != nil {
		return nil, fmt.Errorf("email sender worker: invalid sender config: %w", err)
	}

	// Transport is not yet implemented (#465). Fail at startup rather than
	// silently skipping delivery so an operator knows the worker is misconfigured.
	if transport == nil {
		return nil, fmt.Errorf(
			"email sender worker enabled (EMAIL_SENDER_WORKER_ENABLED=true): %w",
			errTransportNotConfigured,
		)
	}

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:      deps.Repo,
		Transport: transport,
		Tx:        deps.Tx,
		Clock:     deps.Clock,
		Registry:  deps.Registry,
		Sender:    sender,
	})

	return worker.NewEmailSenderWorker(worker.EmailSenderWorkerParams{
		Executor:       cmd,
		Logger:         deps.Logger,
		TracerProvider: deps.TracerProvider,
		MeterProvider:  deps.MeterProvider,
	}), nil
}
