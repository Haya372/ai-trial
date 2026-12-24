package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/metric/metricdata/metricdatatest"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const (
	unlinkIdentityMetric   = "identity_unlink_total"
	unlinkIdentityProvider = "mock"
)

type stubUnlinkIdentityExec struct {
	calls int
	in    ssouc.UnlinkIdentityInput
	err   error
}

func (s *stubUnlinkIdentityExec) Execute(_ context.Context, in ssouc.UnlinkIdentityInput) error {
	s.calls++
	s.in = in
	return s.err
}

type unlinkIdentityTest struct {
	exec   *stubUnlinkIdentityExec
	reader *sdkmetric.ManualReader
	user   user.User
	sess   session.Session
	rec    *httptest.ResponseRecorder
	logs   string
}

// deleteIdentity serves the request with a context prepared the way the
// router and RequireAuth do, with the provider, the user and the session in
// it. registered is what the provider lookup answers.
func deleteIdentity(
	t *testing.T, provider string, registered bool, exec *stubUnlinkIdentityExec,
) *unlinkIdentityTest {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	logger, logs := newBufferLogger()
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	ut := &unlinkIdentityTest{
		exec:   exec,
		reader: reader,
		user:   u,
		sess:   sessiontest.New(t, uuid.New(), u.ID(), time.Now().Add(time.Hour)),
		rec:    httptest.NewRecorder(),
	}
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", provider)
	ctx := context.WithValue(t.Context(), chi.RouteCtxKey, rctx)
	ctx = context.WithValue(ctx, ctxkey.User, ut.user)
	ctx = context.WithValue(ctx, ctxkey.Session, ut.sess)
	handler.NewIdentityHandler(exec, &stubProviderLookup{has: registered}, mp, logger).UnlinkIdentity(ut.rec,
		httptest.NewRequestWithContext(ctx, http.MethodDelete, "/auth/me/identities/"+provider, nil))
	ut.logs = logs.String()
	return ut
}

// assertUnlinkCounted checks that the response was counted once with
// provider and result, or not at all when result is empty.
func assertUnlinkCounted(t *testing.T, reader *sdkmetric.ManualReader, provider, result string) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	var got []metricdata.DataPoint[int64]
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == unlinkIdentityMetric {
				got = append(got, sum.DataPoints...)
			}
		}
	}
	if result == "" {
		if len(got) != 0 {
			t.Errorf("%s data points = %+v, want none", unlinkIdentityMetric, got)
		}
		return
	}
	if len(got) != 1 {
		t.Fatalf("%s data points = %+v, want one", unlinkIdentityMetric, got)
	}
	metricdatatest.AssertEqual(t, metricdata.DataPoint[int64]{
		Attributes: attribute.NewSet(attribute.String("provider", provider), attribute.String("result", result)),
		Value:      1,
	}, got[0], metricdatatest.IgnoreTimestamp())
}

func TestIdentityHandler_UnlinkIdentity_unlinked_returns204(t *testing.T) {
	ut := deleteIdentity(t, unlinkIdentityProvider, true, &stubUnlinkIdentityExec{})

	if ut.rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204: %s", ut.rec.Code, ut.rec.Body.String())
	}
	if ut.rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", ut.rec.Body.String())
	}
	want := ssouc.UnlinkIdentityInput{User: ut.user, Session: ut.sess, Provider: unlinkIdentityProvider}
	if ut.exec.in != want {
		t.Errorf("input = %+v, want %+v", ut.exec.in, want)
	}
	assertUnlinkCounted(t, ut.reader, unlinkIdentityProvider, "unlinked")
}

func TestIdentityHandler_UnlinkIdentity_errors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
		wantResult string
	}{
		{caseReauthExpired, fmt.Errorf("check: %w", authuc.ErrReauthRequired), http.StatusForbidden,
			reauthRequiredBody, resultReauthRequired},
		{caseNoPassword, fmt.Errorf("unlink: %w", useridentity.ErrPasswordRequiredForUnlink), http.StatusConflict,
			`{"code":"CONFLICT","message":"Set a password before unlinking the identity","details":[` +
				`{"field":"","code":"PASSWORD_REQUIRED","message":"Set a password before unlinking the identity"}]}`,
			"password_required"},
		{caseUserDeleted, fmt.Errorf("lock: %w", user.ErrUserNotFound), http.StatusUnauthorized,
			accountUnauthorizedBody, ""},
		{caseSessionDeleted, fmt.Errorf("check: %w", session.ErrSessionNotFound), http.StatusUnauthorized,
			accountUnauthorizedBody, ""},
		{caseUnmappedDomainError, user.ErrPasswordNotSet, http.StatusInternalServerError,
			accountInternalBody, resultErrorInternal},
		{caseUnexpectedFailure, errUnexpected, http.StatusInternalServerError, accountInternalBody, resultErrorInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ut := deleteIdentity(t, unlinkIdentityProvider, true, &stubUnlinkIdentityExec{err: tt.err})

			if ut.rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", ut.rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(ut.rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			assertUnlinkCounted(t, ut.reader, unlinkIdentityProvider, tt.wantResult)
		})
	}
}

// A path value that is not registered is labelled unknown, so arbitrary
// strings do not inflate the label's cardinality (SPEC-014).
func TestIdentityHandler_UnlinkIdentity_unknownProvider_returns400LabelledUnknown(t *testing.T) {
	ut := deleteIdentity(t, "attacker-chosen", false, &stubUnlinkIdentityExec{
		err: fmt.Errorf("%w: %q", ssouc.ErrUnknownIdentityProvider, "attacker-chosen"),
	})

	if ut.rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", ut.rec.Code)
	}
	want := `{"code":"VALIDATION_ERROR","message":"Unknown identity provider"}`
	if got := strings.TrimSpace(ut.rec.Body.String()); got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
	assertUnlinkCounted(t, ut.reader, "unknown", resultErrorValidation)
}

// A 403 for an unregistered provider is labelled unknown too, not only a 400.
func TestIdentityHandler_UnlinkIdentity_reauthRequiredWithUnknownProvider_labelledUnknown(t *testing.T) {
	ut := deleteIdentity(t, "attacker-chosen", false, &stubUnlinkIdentityExec{err: authuc.ErrReauthRequired})

	if ut.rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", ut.rec.Code)
	}
	assertUnlinkCounted(t, ut.reader, "unknown", resultReauthRequired)
}

func TestIdentityHandler_UnlinkIdentity_notAuthenticated_returns401WithoutExecute(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	exec := &stubUnlinkIdentityExec{}
	rec := httptest.NewRecorder()
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", unlinkIdentityProvider)
	ctx := context.WithValue(t.Context(), chi.RouteCtxKey, rctx)
	handler.NewIdentityHandler(exec, &stubProviderLookup{has: true}, mp, testLogger).UnlinkIdentity(rec,
		httptest.NewRequestWithContext(ctx, http.MethodDelete, "/auth/me/identities/mock", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if exec.calls != 0 {
		t.Errorf("Execute() called %d times, want 0", exec.calls)
	}
	assertUnlinkCounted(t, reader, "", "")
}

func TestIdentityHandler_UnlinkIdentity_internalError_logsUser(t *testing.T) {
	ut := deleteIdentity(t, unlinkIdentityProvider, true, &stubUnlinkIdentityExec{err: errInternal})

	if !strings.Contains(ut.logs, `"level":"ERROR"`) || !strings.Contains(ut.logs, ut.user.ID().String()) {
		t.Errorf("logs = %s, want an ERROR with the user ID", ut.logs)
	}
}
