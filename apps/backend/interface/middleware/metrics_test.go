package middleware_test

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/go-chi/chi/v5"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/Haya372/ai-trial/backend/interface/middleware"
)

// metricsFixture creates a ManualReader-backed MeterProvider and a chi
// router with the Metrics middleware pre-registered on the given route.
type metricsFixture struct {
	router *chi.Mux
	reader *sdkmetric.ManualReader
}

func newMetricsFixture(t *testing.T, route string, status int) metricsFixture {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() {
		if err := mp.Shutdown(context.Background()); err != nil {
			t.Errorf("mp.Shutdown: %v", err)
		}
	})

	r := chi.NewRouter()
	r.Use(middleware.Metrics(mp))
	r.Get(route, handlerWithStatus(status).ServeHTTP)

	return metricsFixture{router: r, reader: reader}
}

func (f metricsFixture) collect(t *testing.T) metricdata.ResourceMetrics {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := f.reader.Collect(t.Context(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	return rm
}

func findMetric(rm *metricdata.ResourceMetrics, name string) (metricdata.Metrics, bool) {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return m, true
			}
		}
	}
	return metricdata.Metrics{}, false
}

func sumDataPoints(m metricdata.Metrics) int64 {
	if sum, ok := m.Data.(metricdata.Sum[int64]); ok {
		var total int64
		for _, dp := range sum.DataPoints {
			total += dp.Value
		}
		return total
	}
	return 0
}

func TestMetricsMW_countsRequest(t *testing.T) {
	fx := newMetricsFixture(t, "/events", http.StatusOK)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/events", nil)
	fx.router.ServeHTTP(httptest.NewRecorder(), req)

	rm := fx.collect(t)
	m, ok := findMetric(&rm, "http_requests_total")
	if !ok {
		t.Fatal("http_requests_total metric not found")
	}
	if got := sumDataPoints(m); got != 1 {
		t.Errorf("http_requests_total: expected 1, got %d", got)
	}
}

func TestMetricsMW_countsError_on4xx(t *testing.T) {
	fx := newMetricsFixture(t, "/events", http.StatusBadRequest)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/events", nil)
	fx.router.ServeHTTP(httptest.NewRecorder(), req)

	rm := fx.collect(t)
	m, ok := findMetric(&rm, "http_errors_total")
	if !ok {
		t.Fatal("http_errors_total metric not found")
	}
	if got := sumDataPoints(m); got != 1 {
		t.Errorf("http_errors_total: expected 1, got %d", got)
	}
}

func TestMetricsMW_doesNotCountError_on2xx(t *testing.T) {
	fx := newMetricsFixture(t, "/events", http.StatusOK)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/events", nil)
	fx.router.ServeHTTP(httptest.NewRecorder(), req)

	rm := fx.collect(t)
	if _, ok := findMetric(&rm, "http_errors_total"); ok {
		t.Error("http_errors_total should not have data points for 2xx response")
	}
}

func TestMetricsMW_recordsDuration(t *testing.T) {
	fx := newMetricsFixture(t, "/events", http.StatusOK)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/events", nil)
	fx.router.ServeHTTP(httptest.NewRecorder(), req)

	rm := fx.collect(t)
	m, ok := findMetric(&rm, "http_request_duration_seconds")
	if !ok {
		t.Fatal("http_request_duration_seconds metric not found")
	}
	hist, ok := m.Data.(metricdata.Histogram[float64])
	if !ok {
		t.Fatal("http_request_duration_seconds is not a Histogram")
	}
	if len(hist.DataPoints) == 0 || hist.DataPoints[0].Count == 0 {
		t.Error("http_request_duration_seconds should have recorded a data point")
	}
}

func TestMetricsMW_usesRoutePattern_notRawPath(t *testing.T) {
	fx := newMetricsFixture(t, "/events/{id}", http.StatusOK)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/events/abc-123", nil)
	fx.router.ServeHTTP(httptest.NewRecorder(), req)

	rm := fx.collect(t)
	m, ok := findMetric(&rm, "http_requests_total")
	if !ok {
		t.Fatal("http_requests_total metric not found")
	}
	sum, ok := m.Data.(metricdata.Sum[int64])
	if !ok || len(sum.DataPoints) == 0 {
		t.Fatal("no data points in http_requests_total")
	}

	dp := sum.DataPoints[0]
	pathVal, ok2 := (&dp.Attributes).Value("path")
	if !ok2 {
		t.Fatal("path attribute not found in data points")
	}
	if pathVal.AsString() != "/events/{id}" {
		t.Errorf("expected path=/events/{id}, got path=%s", pathVal.AsString())
	}
}

// The latency SLI counts requests that finish within 300ms via the le="0.3"
// bucket, so the bucket boundaries must be second-scale and include 0.3.
func TestMetricsMW_durationBuckets_includeLatencySLOThreshold(t *testing.T) {
	fx := newMetricsFixture(t, "/test", http.StatusOK)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/test", nil)
	fx.router.ServeHTTP(httptest.NewRecorder(), req)

	rm := fx.collect(t)
	m, ok := findMetric(&rm, "http_request_duration_seconds")
	if !ok {
		t.Fatal("http_request_duration_seconds metric not found")
	}
	hist, ok := m.Data.(metricdata.Histogram[float64])
	if !ok || len(hist.DataPoints) == 0 {
		t.Fatal("no data points in http_request_duration_seconds")
	}

	want := []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.3, 0.5, 1, 2.5, 5, 10}
	if !slices.Equal(hist.DataPoints[0].Bounds, want) {
		t.Errorf("expected bounds %v, got %v", want, hist.DataPoints[0].Bounds)
	}
}

const (
	class5xx   = "5xx"
	classOther = "other"
)

// sloResponsesByClass returns the http_slo_responses_total value per class
// label, and whether the metric was exported at all.
func sloResponsesByClass(t *testing.T, rm *metricdata.ResourceMetrics) (map[string]int64, bool) {
	t.Helper()
	m, ok := findMetric(rm, "http_slo_responses_total")
	if !ok {
		return nil, false
	}
	sum, ok := m.Data.(metricdata.Sum[int64])
	if !ok {
		t.Fatal("http_slo_responses_total is not an int64 Sum")
	}
	got := make(map[string]int64)
	for _, dp := range sum.DataPoints {
		class, _ := (&dp.Attributes).Value("class")
		got[class.AsString()] += dp.Value
	}
	return got, true
}

// Prometheus' increase() ignores a series' first sample, so both classes must
// be exported as 0 before any request; otherwise the first 5xx is lost.
func TestMetricsMW_sloResponses_exportedAsZeroBeforeAnyRequest(t *testing.T) {
	fx := newMetricsFixture(t, "/events", http.StatusOK)

	rm := fx.collect(t)
	got, ok := sloResponsesByClass(t, &rm)
	if !ok {
		t.Fatal("http_slo_responses_total metric not found")
	}
	want := map[string]int64{class5xx: 0, classOther: 0}
	if !maps.Equal(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

func TestMetricsMW_sloResponses_countsByClass(t *testing.T) {
	tests := []struct {
		name   string
		status int
		want   map[string]int64
	}{
		{"2xx counts as other", http.StatusOK, map[string]int64{class5xx: 0, classOther: 1}},
		{"4xx counts as other", http.StatusNotFound, map[string]int64{class5xx: 0, classOther: 1}},
		{"500 counts as 5xx", http.StatusInternalServerError, map[string]int64{class5xx: 1, classOther: 0}},
		{"599 counts as 5xx", 599, map[string]int64{class5xx: 1, classOther: 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fx := newMetricsFixture(t, "/events", tt.status)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/events", nil)
			fx.router.ServeHTTP(httptest.NewRecorder(), req)

			rm := fx.collect(t)
			got, _ := sloResponsesByClass(t, &rm)
			if !maps.Equal(got, tt.want) {
				t.Errorf("expected %v, got %v", tt.want, got)
			}
		})
	}
}

// /health and /metrics are probes, not user traffic, so they are outside the
// availability SLO even when they fail.
func TestMetricsMW_sloResponses_excludesProbePaths(t *testing.T) {
	for _, path := range []string{"/health", "/metrics"} {
		t.Run(path, func(t *testing.T) {
			fx := newMetricsFixture(t, path, http.StatusInternalServerError)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
			fx.router.ServeHTTP(httptest.NewRecorder(), req)

			rm := fx.collect(t)
			got, _ := sloResponsesByClass(t, &rm)
			want := map[string]int64{class5xx: 0, classOther: 0}
			if !maps.Equal(got, want) {
				t.Errorf("expected %v, got %v", want, got)
			}
		})
	}
}
