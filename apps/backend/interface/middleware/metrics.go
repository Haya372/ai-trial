package middleware

import (
	"net/http"
	"strconv"
	"time"

	chimw "github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/interface/route"
)

// durationBucketBoundaries are second-scale bounds for
// http_request_duration_seconds. The OTel default bounds assume milliseconds,
// which would put almost every request into a single bucket. 0.3 is the
// latency SLO threshold (ADR-044); the SLI reads the le="0.3" bucket.
var durationBucketBoundaries = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.3, 0.5, 1, 2.5, 5, 10}

// Metrics returns a middleware that records RED (Rate, Errors, Duration)
// metrics for every HTTP request using the given MeterProvider.
//
// Label cardinality is kept safe by using chi's route pattern (e.g.
// /events/{id}) instead of the raw request path.
func Metrics(mp metric.MeterProvider) func(http.Handler) http.Handler {
	meter := mp.Meter("github.com/Haya372/ai-trial/backend")

	requestsTotal, _ := meter.Int64Counter(
		"http_requests_total",
		metric.WithDescription("Total number of HTTP requests"),
	)
	errorsTotal, _ := meter.Int64Counter(
		"http_errors_total",
		metric.WithDescription("Total number of HTTP 4xx/5xx responses"),
	)
	durationSecs, _ := meter.Float64Histogram(
		"http_request_duration_seconds",
		metric.WithDescription("HTTP request latency in seconds"),
		metric.WithExplicitBucketBoundaries(durationBucketBoundaries...),
	)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ww := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
			start := time.Now()
			next.ServeHTTP(ww, r)

			status := statusOf(ww)
			elapsed := time.Since(start).Seconds()
			routePattern := route.Pattern(r)

			attrs := []attribute.KeyValue{
				attribute.String("method", r.Method),
				attribute.String("path", routePattern),
				attribute.String("status", strconv.Itoa(status)),
			}
			attrOpt := metric.WithAttributes(attrs...)

			requestsTotal.Add(r.Context(), 1, attrOpt)
			if status >= 400 {
				errorsTotal.Add(r.Context(), 1, attrOpt)
			}
			durationSecs.Record(r.Context(), elapsed,
				metric.WithAttributes(
					attribute.String("method", r.Method),
					attribute.String("path", routePattern),
				),
			)
		})
	}
}
