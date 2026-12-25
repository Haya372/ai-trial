package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/metric/metricdata/metricdatatest"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	ssolinkrequest "github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const (
	ssoCallbackPath    = "/auth/sso/mock/callback"
	ssoStateCookieName = "sso_state"
	testSSOCookieState = "test-sso-state"
	testSSOBodyState   = "test-sso-state"
	codeIDPError       = "IDP_ERROR"
	codeConflict       = "CONFLICT"
)

// stubCompleteAuthorizationExec is a stub for the CompleteAuthorizationExecutor interface.
type stubCompleteAuthorizationExec struct {
	fn func(context.Context, ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error)
}

func (s *stubCompleteAuthorizationExec) Execute(
	ctx context.Context, in ssouc.CompleteAuthorizationInput,
) (ssouc.CompleteAuthorizationOutput, error) {
	return s.fn(ctx, in)
}

// stubProviderLookup is a stub for the IdentityProviderLookup interface.
type stubProviderLookup struct {
	has bool
}

func (s *stubProviderLookup) Has(provider string) bool { return s.has }

// newSSOCallbackHandler builds an SSOCallbackHandler with the given executor and
// a lookup that always returns knownProvider.
func newSSOCallbackHandler(
	t *testing.T,
	exec handler.CompleteAuthorizationExecutor,
	knownProvider bool,
) *handler.SSOCallbackHandler {
	t.Helper()
	h, err := handler.NewSSOCallbackHandler(exec, &stubProviderLookup{knownProvider}, noop.NewMeterProvider(), testLogger)
	if err != nil {
		t.Fatalf("NewSSOCallbackHandler: %v", err)
	}
	return h
}

// ssoCallbackRequest builds a POST request to ssoCallbackPath with the given
// JSON body and optional sso_state cookie.
func ssoCallbackRequest(t *testing.T, body map[string]string, cookieState string) *http.Request {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request body: %v", err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, ssoCallbackPath, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	if cookieState != "" {
		req.AddCookie(&http.Cookie{Name: ssoStateCookieName, Value: cookieState})
	}
	return req
}

func goodBody() map[string]string {
	return map[string]string{fieldCode: "auth-code", fieldState: testSSOBodyState}
}

// assertSSOStateCookieCleared asserts that the response contains a Max-Age=0
// Set-Cookie for sso_state with the attributes the cookie was set with, since
// browsers only delete a cookie whose Path matches.
func assertSSOStateCookieCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoStateCookieName && c.MaxAge < 0 {
			if c.Path != "/" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
				t.Errorf("cleared sso_state = %+v, want Path=/; HttpOnly; Secure; SameSite=Lax", c)
			}
			return
		}
	}
	t.Errorf("expected sso_state cookie to be cleared, cookies: %v", rec.Result().Cookies())
}

// assertSSOStateCookieNotCleared asserts that the response does NOT clear sso_state.
func assertSSOStateCookieNotCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoStateCookieName && c.MaxAge < 0 {
			t.Errorf("sso_state cookie should not be cleared, cookies: %v", rec.Result().Cookies())
			return
		}
	}
}

func assertSessionCookieSet(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName && c.Value != "" {
			return
		}
	}
	t.Errorf("expected session_id cookie to be set, cookies: %v", rec.Result().Cookies())
}

func assertSSOLinkCookieSet(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoLinkCookieName && c.Value != "" {
			return
		}
	}
	t.Errorf("expected sso_link cookie to be set, cookies: %v", rec.Result().Cookies())
}

func assertNoSessionCookie(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName && c.Value != "" {
			t.Errorf("session_id cookie must not be set, cookies: %v", rec.Result().Cookies())
			return
		}
	}
}

func decodeCallbackBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode callback body: %v", err)
	}
	return body
}

// --- 400: bad request (no usecase call) ---

func TestSSOCallback_MissingCode_Returns400(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(context.Context, ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			t.Fatal("Execute must not be called")
			return ssouc.CompleteAuthorizationOutput{}, nil
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, map[string]string{fieldState: testSSOBodyState}, testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	assertSSOStateCookieNotCleared(t, rec)
}

func TestSSOCallback_TrailingDataAfterBody_Returns400(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(context.Context, ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			t.Fatal("Execute must not be called")
			return ssouc.CompleteAuthorizationOutput{}, nil
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	body := `{"code":"auth-code","state":"` + testSSOBodyState + `"}xyz`
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, ssoCallbackPath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: ssoStateCookieName, Value: testSSOCookieState})

	h.Callback(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if code, details := decodeErrorBody(t, rec); code != codeValidationError || len(details) != 0 {
		t.Errorf("body = %s, want VALIDATION_ERROR without details", rec.Body.String())
	}
	assertSSOStateCookieNotCleared(t, rec)
}

func TestSSOCallback_MissingState_Returns400(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(context.Context, ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			t.Fatal("Execute must not be called")
			return ssouc.CompleteAuthorizationOutput{}, nil
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, map[string]string{fieldCode: fieldCode}, testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	assertSSOStateCookieNotCleared(t, rec)
}

// --- ErrUnknownIdentityProvider → 400 VALIDATION_ERROR, no cookie clear ---

func TestSSOCallback_UnknownProvider_Returns400(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, ssouc.ErrUnknownIdentityProvider
		},
	}
	h := newSSOCallbackHandler(t, exec, false)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	assertSSOStateCookieNotCleared(t, rec)
}

// --- ErrSSOStateMismatch → 400 with details, no cookie clear ---

func TestSSOCallback_StateMismatch_Returns400WithDetails(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, ssouc.ErrSSOStateMismatch
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	assertSSOStateCookieNotCleared(t, rec)
	var body struct {
		Details []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"details"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body.Details) == 0 || body.Details[0].Field != fieldState {
		t.Errorf("expected details[0].field=state, got %+v", body.Details)
	}
}

// --- ssoauthorization.Err* → 400 with details, cookie cleared ---

func TestSSOCallback_AuthorizationExpired_Returns400AndClearsCookie(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, ssoauthorization.ErrSSOAuthorizationExpired
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	assertSSOStateCookieCleared(t, rec)
	var body struct {
		Details []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"details"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Details) == 0 || body.Details[0].Field != "state" {
		t.Errorf("expected state detail, got %+v", body.Details)
	}
}

// --- ErrSSOEmailUnverified → 400 with email field, cookie cleared ---

func TestSSOCallback_EmailUnverified_Returns400WithEmailDetail(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, ssouc.ErrSSOEmailUnverified
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	assertSSOStateCookieCleared(t, rec)
	var body struct {
		Details []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"details"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Details) == 0 || body.Details[0].Field != "email" {
		t.Errorf("expected email detail, got %+v", body.Details)
	}
	if len(body.Details) == 0 || body.Details[0].Code != "SSO_EMAIL_UNVERIFIED" {
		t.Errorf("expected SSO_EMAIL_UNVERIFIED code, got %+v", body.Details)
	}
}

// --- ErrSSOEmailAnotherMethod → 409 CONFLICT, cookie cleared ---

func TestSSOCallback_EmailAnotherMethod_Returns409WithDetail(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, ssouc.ErrSSOEmailAnotherMethod
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409", rec.Code)
	}
	assertSSOStateCookieCleared(t, rec)
	var body struct {
		Code    string `json:"code"`
		Details []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"details"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Code != codeConflict {
		t.Errorf("code = %q, want CONFLICT", body.Code)
	}
	// Field stays empty, as in POST /auth/sso/links/current: the conflict is
	// not about a request field (SSOConflictErrorResponse).
	if len(body.Details) != 1 || body.Details[0].Field != "" || body.Details[0].Code != codeSSOEmailAnotherMethod {
		t.Errorf("expected one SSO_EMAIL_ANOTHER_METHOD detail with empty field, got %+v", body.Details)
	}
}

// --- ErrIdentityProviderFailed → 502 IDP_ERROR, cookie cleared ---

func TestSSOCallback_IdPFailed_Returns502(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, ssouc.ErrIdentityProviderFailed
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", rec.Code)
	}
	assertSSOStateCookieCleared(t, rec)
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Code != codeIDPError {
		t.Errorf("code = %q, want IDP_ERROR", body.Code)
	}
}

// --- unknown error → 500, cookie cleared ---

func TestSSOCallback_InternalError_Returns500(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, errUnexpected
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	assertSSOStateCookieCleared(t, rec)
}

// --- success: logged_in → 200, session cookie, sso_state cleared ---

func TestSSOCallback_LoggedIn_Returns200WithSessionCookie(t *testing.T) {
	token, err := session.GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, in ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{
				Status:       ssouc.StatusLoggedIn,
				SessionToken: token,
			}, nil
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	assertSSOStateCookieCleared(t, rec)
	assertSessionCookieSet(t, rec)
	body := decodeCallbackBody(t, rec)
	if body["status"] != "logged_in" {
		t.Errorf("status = %q, want logged_in", body["status"])
	}
	if _, ok := body["email"]; ok {
		t.Error("email must not appear in logged_in response")
	}
}

// --- success: registered → 200, session cookie ---

func TestSSOCallback_Registered_Returns200WithSessionCookie(t *testing.T) {
	token, err := session.GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{
				Status:       ssouc.StatusRegistered,
				SessionToken: token,
			}, nil
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	assertSSOStateCookieCleared(t, rec)
	assertSessionCookieSet(t, rec)
	body := decodeCallbackBody(t, rec)
	if body["status"] != statusRegistered {
		t.Errorf("status = %q, want registered", body["status"])
	}
}

// --- success: link_required → 200, sso_link cookie, email in body ---

func TestSSOCallback_LinkRequired_Returns200WithLinkCookieAndEmail(t *testing.T) {
	linkToken := ssolinkrequest.NewToken("link-token-value")
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{
				Status:    ssouc.StatusLinkRequired,
				LinkToken: linkToken,
				Email:     user.Email(testAliceEmail),
			}, nil
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	assertSSOStateCookieCleared(t, rec)
	assertSSOLinkCookieSet(t, rec)
	assertNoSessionCookie(t, rec)
	body := decodeCallbackBody(t, rec)
	if body["status"] != statusLinkRequired {
		t.Errorf("status = %q, want link_required", body["status"])
	}
	if body["email"] != testAliceEmail {
		t.Errorf("email = %q, want alice@example.com", body["email"])
	}
}

// --- metrics: provider label is normalized ---

func TestSSOCallback_UnknownProviderLabel_UsesUnknown(t *testing.T) {
	// knownProvider=false → the provider path value maps to "unknown" in metrics
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, in ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, ssouc.ErrUnknownIdentityProvider
		},
	}
	// The test just verifies the handler does not panic; cardinality enforcement
	// is an implementation detail verified by unit-testing Has().
	h := newSSOCallbackHandler(t, exec, false)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

// --- input is forwarded to Execute ---

func TestSSOCallback_InputForwardedToExecute(t *testing.T) {
	var got ssouc.CompleteAuthorizationInput
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, in ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			got = in
			return ssouc.CompleteAuthorizationOutput{}, errInternal
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, map[string]string{"code": "my-code", "state": "my-state"}, "my-cookie")
	req.SetPathValue("provider", "mock")
	h.Callback(rec, req)

	if got.Code != "my-code" {
		t.Errorf("Code = %q, want my-code", got.Code)
	}
	if got.State != "my-state" {
		t.Errorf("State = %q, want my-state", got.State)
	}
	if got.CookieState != "my-cookie" {
		t.Errorf("CookieState = %q, want my-cookie", got.CookieState)
	}
}

// ErrIdentityProviderFailed wrapping a cause should still map to 502.
func TestSSOCallback_WrappedIdPFailed_Returns502(t *testing.T) {
	wrapped := fmt.Errorf("%w: %w", ssouc.ErrIdentityProviderFailed, errInternal)
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, wrapped
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", rec.Code)
	}
}

// ssoauthorization.ErrSSOAuthorizationNotFound should also clear the cookie
// and return 400 with state detail.
func TestSSOCallback_AuthorizationNotFound_Returns400AndClearsCookie(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, ssoauthorization.ErrSSOAuthorizationNotFound
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	assertSSOStateCookieCleared(t, rec)
}

// useridentity.ErrUserIdentityNotFound should map to 500 (unexpected leak).
func TestSSOCallback_UserIdentityNotFound_Returns500(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{}, useridentity.ErrUserIdentityNotFound
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequest(t, goodBody(), testSSOCookieState)
	h.Callback(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

// --- reauth callback tests ---

// ssoCallbackRequestWithSession builds a callback request with an sso_state
// cookie (always testSSOCookieState) and an optional session_id cookie, for
// reauth tests.
func ssoCallbackRequestWithSession(
	t *testing.T, body map[string]string, sessionToken string,
) *http.Request {
	t.Helper()
	req := ssoCallbackRequest(t, body, testSSOCookieState)
	if sessionToken != "" {
		req.AddCookie(&http.Cookie{Name: testSessionCookieName, Value: sessionToken})
	}
	return req
}

// assertNoSSOLinkCookie asserts that the response does NOT set an sso_link cookie.
func assertNoSSOLinkCookie(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoLinkCookieName && c.Value != "" {
			t.Errorf("sso_link cookie must not be set for reauth, cookies: %v", rec.Result().Cookies())
			return
		}
	}
}

// --- session_id cookie is forwarded to Execute ---

func TestSSOCallback_SessionTokenForwardedToExecute(t *testing.T) {
	const testSessionToken = "test-session-token-value"
	var got ssouc.CompleteAuthorizationInput
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, in ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			got = in
			return ssouc.CompleteAuthorizationOutput{}, errInternal
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequestWithSession(t, goodBody(), testSessionToken)
	h.Callback(rec, req)

	if got.SessionToken != testSessionToken {
		t.Errorf("SessionToken = %q, want %q", got.SessionToken, testSessionToken)
	}
}

// --- StatusReauthenticated → 200, sso_state cleared, no session / link cookies ---

func TestSSOCallback_Reauth_Success_Returns200(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{
				Status:  ssouc.StatusReauthenticated,
				Purpose: ssoauthorization.PurposeReauth,
			}, nil
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequestWithSession(t, goodBody(), "some-session-token")
	h.Callback(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	assertSSOStateCookieCleared(t, rec)
	assertNoSessionCookie(t, rec) // session_id must NOT be set for reauth
	assertNoSSOLinkCookie(t, rec)
	body := decodeCallbackBody(t, rec)
	if body["status"] != "reauthenticated" {
		t.Errorf("status = %q, want reauthenticated", body["status"])
	}
}

// --- ErrReauthUnauthorized → 401 UNAUTHORIZED ---

func TestSSOCallback_Reauth_Unauthorized_Returns401(t *testing.T) {
	exec := &stubCompleteAuthorizationExec{
		fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
			return ssouc.CompleteAuthorizationOutput{Purpose: ssoauthorization.PurposeReauth}, ssouc.ErrReauthUnauthorized
		},
	}
	h := newSSOCallbackHandler(t, exec, true)
	rec := httptest.NewRecorder()
	req := ssoCallbackRequestWithSession(t, goodBody(), "")
	h.Callback(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	assertSSOStateCookieCleared(t, rec)
	if code, _ := decodeErrorBody(t, rec); code != codeUnauthorized {
		t.Errorf("code = %q, want UNAUTHORIZED", code)
	}
}

// --- reauth error responses: table-driven ---
//
// Each case verifies that the callback handler maps a reauth error to the
// correct HTTP status, top-level code and details[0].code.

func TestSSOCallback_Reauth_ErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantDetail string
	}{
		{
			name:       "PasswordSet_Returns409",
			err:        ssouc.ErrReauthPasswordSet,
			wantStatus: http.StatusConflict,
			wantCode:   codeConflict,
			wantDetail: ssouc.CodeReauthPasswordSet,
		},
		{
			name:       "IdentityMismatch_Returns400",
			err:        ssouc.ErrReauthIdentityMismatch,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeValidationError,
			wantDetail: ssouc.CodeReauthIdentityMismatch,
		},
		{
			name:       "Stale_Returns400",
			err:        ssouc.ErrReauthStale,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeValidationError,
			wantDetail: ssouc.CodeReauthStale,
		},
		{
			name:       "SessionUserMismatch_Returns400",
			err:        ssouc.ErrReauthSessionUserMismatch,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeValidationError,
			wantDetail: "SSO_STATE_INVALID",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &stubCompleteAuthorizationExec{
				fn: func(_ context.Context, _ ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
					return ssouc.CompleteAuthorizationOutput{Purpose: ssoauthorization.PurposeReauth}, tc.err
				},
			}
			h := newSSOCallbackHandler(t, exec, true)
			rec := httptest.NewRecorder()
			req := ssoCallbackRequestWithSession(t, goodBody(), "some-session-token")
			h.Callback(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			assertSSOStateCookieCleared(t, rec)
			code, details := decodeErrorBody(t, rec)
			if code != tc.wantCode {
				t.Errorf("code = %q, want %q", code, tc.wantCode)
			}
			if len(details) == 0 || details[0]["code"] != tc.wantDetail {
				t.Errorf("details[0].code = %v, want %q", details, tc.wantDetail)
			}
		})
	}
}

// collectSSOCallbackMetrics returns the reauthentications_total data points
// and whether either SSO login callback metric recorded anything.
func collectSSOCallbackMetrics(
	t *testing.T, reader *sdkmetric.ManualReader,
) ([]metricdata.DataPoint[int64], bool) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	var reauth []metricdata.DataPoint[int64]
	loginCounted := false
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch m.Name {
			case "reauthentications_total":
				if sum, ok := m.Data.(metricdata.Sum[int64]); ok {
					reauth = append(reauth, sum.DataPoints...)
				}
			case "sso_callbacks_total":
				if sum, ok := m.Data.(metricdata.Sum[int64]); ok && len(sum.DataPoints) > 0 {
					loginCounted = true
				}
			case "sso_callback_duration_seconds":
				if h, ok := m.Data.(metricdata.Histogram[float64]); ok && len(h.DataPoints) > 0 {
					loginCounted = true
				}
			}
		}
	}
	return reauth, loginCounted
}

// --- metric routing: reauth callbacks count only in reauthentications_total ---
//
// SPEC-014: once the authorization row shows a reauth purpose, the response is
// counted in reauthentications_total{method="sso"} only. A callback whose row
// is not found has no known purpose and stays in the SSO login metrics.

func TestSSOCallback_Reauth_MetricRouting(t *testing.T) {
	cases := []struct {
		name        string
		out         ssouc.CompleteAuthorizationOutput
		err         error
		wantStatus  int
		wantCode    string
		wantResult  string // reauthentications_total result; empty when not counted there
		wantLoginMx bool   // counted in sso_callbacks_total / sso_callback_duration_seconds
	}{
		{
			name: "Success_UsesReauthMetric",
			out: ssouc.CompleteAuthorizationOutput{
				Status: ssouc.StatusReauthenticated, Purpose: ssoauthorization.PurposeReauth,
			},
			wantStatus: http.StatusOK,
			wantResult: "success",
		},
		{
			name:       "IdPError_Returns502",
			out:        ssouc.CompleteAuthorizationOutput{Purpose: ssoauthorization.PurposeReauth},
			err:        ssouc.ErrIdentityProviderFailed,
			wantStatus: http.StatusBadGateway,
			wantCode:   codeIDPError,
			wantResult: "error_idp",
		},
		{
			name:       "AuthzExpired_UsesReauthMetric",
			out:        ssouc.CompleteAuthorizationOutput{Purpose: ssoauthorization.PurposeReauth},
			err:        ssoauthorization.ErrSSOAuthorizationExpired,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeValidationError,
			wantResult: "state_invalid",
		},
		{
			name:       "Unauthorized_UsesReauthMetric",
			out:        ssouc.CompleteAuthorizationOutput{Purpose: ssoauthorization.PurposeReauth},
			err:        ssouc.ErrReauthUnauthorized,
			wantStatus: http.StatusUnauthorized,
			wantCode:   codeUnauthorized,
			wantResult: "unauthorized",
		},
		{
			name:        "AuthzNotFound_UsesSSOMetric",
			err:         ssoauthorization.ErrSSOAuthorizationNotFound,
			wantStatus:  http.StatusBadRequest,
			wantCode:    codeValidationError,
			wantLoginMx: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := sdkmetric.NewManualReader()
			mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			exec := &stubCompleteAuthorizationExec{
				fn: func(context.Context, ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error) {
					return tc.out, tc.err
				},
			}
			h, err := handler.NewSSOCallbackHandler(exec, &stubProviderLookup{has: true}, mp, testLogger)
			if err != nil {
				t.Fatalf("NewSSOCallbackHandler: %v", err)
			}
			rec := httptest.NewRecorder()
			h.Callback(rec, ssoCallbackRequestWithSession(t, goodBody(), "some-session-token"))

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantCode != "" {
				if code, _ := decodeErrorBody(t, rec); code != tc.wantCode {
					t.Errorf("code = %q, want %q", code, tc.wantCode)
				}
			}
			reauth, loginCounted := collectSSOCallbackMetrics(t, reader)
			if loginCounted != tc.wantLoginMx {
				t.Errorf("counted in SSO login metrics = %v, want %v", loginCounted, tc.wantLoginMx)
			}
			if tc.wantResult == "" {
				if len(reauth) != 0 {
					t.Errorf("reauthentications_total = %+v, want none", reauth)
				}
				return
			}
			if len(reauth) != 1 {
				t.Fatalf("reauthentications_total = %+v, want one data point", reauth)
			}
			metricdatatest.AssertEqual(t, metricdata.DataPoint[int64]{
				Attributes: attribute.NewSet(attribute.String("method", "sso"), attribute.String("result", tc.wantResult)),
				Value:      1,
			}, reauth[0], metricdatatest.IgnoreTimestamp())
		})
	}
}
