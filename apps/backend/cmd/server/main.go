package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	// Recurring series resolve IANA time zone names without relying on the
	// runtime's zoneinfo database (ADR-037).
	_ "time/tzdata"

	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"

	"github.com/Haya372/ai-trial/backend/infrastructure/di"
	"github.com/Haya372/ai-trial/backend/infrastructure/telemetry"
	"github.com/Haya372/ai-trial/backend/interface/worker"
)

const (
	defaultPort     = "8080"
	shutdownTimeout = 5 * time.Second
)

// newHTTPServer bounds how long a client may take to send a request.
// ReadTimeout also covers the body that LimitRequestBody reads before
// authentication, so a client trickling it cannot hold a connection (ADR-054).
func newHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
	}
}

func main() {
	if err := start(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func start() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	c, err := di.NewContainer(ctx)
	if err != nil {
		return fmt.Errorf("build DI container: %w", err)
	}

	return c.Invoke(run)
}

func run(
	r *chi.Mux,
	logger *slog.Logger,
	tel telemetry.Providers,
	emailWorker *worker.EmailSenderWorker,
	redisClient *redis.Client,
) error {
	// Deferred (not tied to the graceful-shutdown path below) so pending
	// spans/metrics are flushed even if the server fails to start.
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := tel.Shutdown(shutdownCtx); err != nil {
			logger.Error("shutdown telemetry", "error", err)
		}
	}()

	// Deferred after the telemetry shutdown so it runs first on return, which
	// is after srv.Shutdown has drained in-flight requests that use Redis.
	defer func() {
		if err := redisClient.Close(); err != nil {
			logger.Error("close redis client", "error", err)
		}
	}()

	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}
	srv := newHTTPServer(":"+port, r)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	workerDone := startEmailWorker(ctx, emailWorker, logger)

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("server starting", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	select {
	case err := <-serverErr:
		if err != nil {
			return fmt.Errorf("server failed to start: %w", err)
		}
		return nil
	case <-ctx.Done():
		stop()
	}

	logger.Info("shutting down server")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	waitForWorker(shutdownCtx, workerDone, logger)

	return <-serverErr
}

// startEmailWorker starts the worker in a goroutine when it is non-nil and
// returns a channel that is closed when the worker exits.
func startEmailWorker(ctx context.Context, w *worker.EmailSenderWorker, logger *slog.Logger) <-chan struct{} {
	done := make(chan struct{})
	if w == nil {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		logger.Info("email sender worker starting")
		w.Run(ctx)
		logger.Info("email sender worker stopped")
	}()
	return done
}

// waitForWorker waits for the worker goroutine to stop, logging if it exceeds
// the shutdown deadline.
func waitForWorker(shutdownCtx context.Context, done <-chan struct{}, logger *slog.Logger) {
	select {
	case <-done:
	case <-shutdownCtx.Done():
		logger.Warn("email sender worker did not stop within shutdown timeout")
	}
}
