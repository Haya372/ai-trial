// package di (not di_test): newRouter is unexported wiring with no public API
// surface worth exporting solely for tests.
package di

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/session"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/usecase"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
)

const routerTestToken = "router-test-token"

// newRouter is built with nil handlers: only routes that respond without
// calling one are exercised, so no database or use case is needed.
func newNilHandlerTestRouter(t *testing.T, token string) http.Handler {
	t.Helper()
	r, _ := newNilHandlerTestRouterWithReader(t, token)
	return r
}

// newNilHandlerTestRouterWithReader also returns the reader of the router's
// HTTP metrics, for tests that check which labels a route records.
func newNilHandlerTestRouterWithReader(t *testing.T, token string) (http.Handler, *sdkmetric.ManualReader) {
	t.Helper()
	t.Setenv("METRICS_BEARER_TOKEN", token)
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	return newRouter(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		slog.New(slog.DiscardHandler),
		tracenoop.NewTracerProvider(),
		mp,
		reader,
		nil, // no trusted proxies in tests
	), reader
}

func TestNewRouter_metricsRequiresBearerToken(t *testing.T) {
	tests := []struct {
		name       string
		token      string
		authHeader string
		wantStatus int
	}{
		{"valid token", routerTestToken, "Bearer " + routerTestToken, http.StatusOK},
		{"no header", routerTestToken, "", http.StatusUnauthorized},
		{"wrong token", routerTestToken, "Bearer other", http.StatusUnauthorized},
		{"token not configured", "", "Bearer " + routerTestToken, http.StatusUnauthorized},
		{"token not configured and empty bearer", "", "Bearer ", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newNilHandlerTestRouter(t, tt.token)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil)
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

// Without a cookie neither SSO link route reaches a use case, so the handler
// can be built without a database to check that both routes are public.
func TestNewRouter_ssoLinkRoutesArePublic(t *testing.T) {
	tests := []struct {
		method     string
		wantStatus int
	}{
		{http.MethodGet, http.StatusGone},
		{http.MethodDelete, http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			reader := sdkmetric.NewManualReader()
			mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			r := newRouter(
				nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
				handler.NewSSOLinkHandler(nil, nil, nil, mp, slog.New(slog.DiscardHandler)),
				nil, nil, nil, nil, nil, nil, nil, nil, nil,
				nil, nil,
				slog.New(slog.DiscardHandler),
				tracenoop.NewTracerProvider(),
				mp,
				reader,
				nil, // no trusted proxies in tests
			)

			req := httptest.NewRequestWithContext(t.Context(), tt.method, "/auth/sso/links/current", nil)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

// An unknown provider is rejected before the use case touches the database or
// Redis, so the route can be checked to be public and to receive the client
// IP without either.
func TestNewRouter_ssoAuthorizationRouteIsPublic(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	logger := slog.New(slog.DiscardHandler)
	create := sso.NewCreateAuthorizationCommand(
		sso.NewIdentityProviderRegistry(nil), nil, nil, nil, usecase.RealClock{}, logger,
	)
	r := newRouter(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		handler.NewSSOAuthorizationHandler(create, logger),
		nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil,
		logger,
		tracenoop.NewTracerProvider(),
		mp,
		reader,
		nil, // no trusted proxies in tests
	)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/sso/unknown/authorizations", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

// RequireAuth rejects a request without a cookie before it reaches the nil
// handler and repositories.
func TestNewRouter_reauthenticationRouteRequiresAuth(t *testing.T) {
	r := newNilHandlerTestRouter(t, routerTestToken)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/me/reauthentications", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

// captureAuthorizationExecutor records the input so the test can see which
// user the route resolved before the use case runs.
type captureAuthorizationExecutor struct {
	in sso.CreateAuthorizationInput
}

func (c *captureAuthorizationExecutor) Execute(
	_ context.Context, in sso.CreateAuthorizationInput,
) (sso.CreateAuthorizationOutput, error) {
	c.in = in
	return sso.CreateAuthorizationOutput{
		AuthorizationURL: "https://idp.example/authorize",
		State:            ssoauthorization.NewState("state"),
	}, nil
}

// A reauth authorization needs the signed-in user (SPEC-014), so the route
// must resolve the session cookie even though it stays public for login.
func TestNewRouter_ssoAuthorizationRouteResolvesSessionForReauth(t *testing.T) {
	ctrl := gomock.NewController(t)
	token := session.NewToken("router-test-session")
	userID := uuid.New()
	email, err := user.NewEmail("reauth@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	u := user.New(userID, email, "Reauth User", user.NewPasswordFromHash("hash"))
	sessRepo := sessionmock.NewMockRepository(ctrl)
	userRepo := usermock.NewMockRepository(ctrl)
	sessRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), token.Hash()).
		Return(sessiontest.New(t, uuid.New(), userID, time.Now().Add(time.Hour)), nil)
	userRepo.EXPECT().FindByID(gomock.Any(), userID).Return(u, nil)

	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	logger := slog.New(slog.DiscardHandler)
	exec := &captureAuthorizationExecutor{}
	r := newRouter(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		handler.NewSSOAuthorizationHandler(exec, logger),
		nil, nil, nil, nil, nil, nil, nil, nil,
		sessRepo, userRepo,
		logger,
		tracenoop.NewTracerProvider(),
		mp,
		reader,
		nil, // no trusted proxies in tests
	)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/auth/sso/mock/authorizations", strings.NewReader(`{"purpose":"reauth"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "session_id", Value: "router-test-session"})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if exec.in.User == nil || exec.in.User.ID() != userID {
		t.Errorf("use case user = %v, want the session user %s", exec.in.User, userID)
	}
}

// RequireAuth rejects a request without a cookie before it reaches the nil
// handler and repositories.
func TestNewRouter_passwordRoutesRequireAuth(t *testing.T) {
	for _, path := range []string{"/auth/me/password", "/auth/me/password-setup"} {
		t.Run(path, func(t *testing.T) {
			r := newNilHandlerTestRouter(t, routerTestToken)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, nil)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", rec.Code)
			}
		})
	}
}

// RequireAuth rejects a request without a cookie before it reaches the nil
// handler and repositories.
func TestNewRouter_disableTwoFactorRouteRequiresAuth(t *testing.T) {
	r := newNilHandlerTestRouter(t, routerTestToken)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/auth/me/two-factor-authentication", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

// RequireAuth rejects a request without a cookie before it reaches the nil
// handler and repositories.
func TestNewRouter_emailChangeRequestRouteRequiresAuth(t *testing.T) {
	r := newNilHandlerTestRouter(t, routerTestToken)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/me/email-change-requests", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

// RequireAuth rejects a request without a cookie before it reaches the nil
// handler and repositories.
func TestNewRouter_withdrawalRouteRequiresAuth(t *testing.T) {
	r := newNilHandlerTestRouter(t, routerTestToken)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/auth/me", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

// The body limit runs before RequireAuth, so an oversized body is rejected
// without a session and never reaches the nil handler (ADR-054).
func TestNewRouter_oversizedBodyReturns413(t *testing.T) {
	r := newNilHandlerTestRouter(t, routerTestToken)

	body := strings.NewReader(strings.Repeat("a", int(mw.MaxRequestBodyBytes)+1))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/events", body)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", rec.Code)
	}
}

// RequireAuth rejects a request without a cookie before it reaches the nil
// handler, so this needs no database.
func TestNewRouter_freeBusyRouteRequiresAuth(t *testing.T) {
	r := newNilHandlerTestRouter(t, routerTestToken)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/free-busy/some-token", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

// SPEC-015 measures the viewing API's latency and its 404 and 410 responses
// by filtering http_request_duration_seconds and http_requests_total on path
// and status, so the path must be the route pattern, not the token.
func TestNewRouter_freeBusyRouteRecordsMetricsByRoutePattern(t *testing.T) {
	r, reader := newNilHandlerTestRouterWithReader(t, routerTestToken)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/free-busy/some-token", nil)
	r.ServeHTTP(httptest.NewRecorder(), req)

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	wantPath := attribute.String("path", "/free-busy/{token}")
	for _, name := range []string{"http_requests_total", "http_request_duration_seconds"} {
		if !hasDataPointWith(rm, name, wantPath) {
			t.Errorf("%s: no data point with %v", name, wantPath)
		}
	}
}

func hasDataPointWith(rm metricdata.ResourceMetrics, name string, attr attribute.KeyValue) bool {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, dp := range data.DataPoints {
					if v, ok := dp.Attributes.Value(attr.Key); ok && v == attr.Value {
						return true
					}
				}
			case metricdata.Histogram[float64]:
				for _, dp := range data.DataPoints {
					if v, ok := dp.Attributes.Value(attr.Key); ok && v == attr.Value {
						return true
					}
				}
			}
		}
	}
	return false
}
