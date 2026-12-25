package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

// --- stubs for executor interfaces ---

type stubSignupExec struct {
	fn func(context.Context, authuc.SignupInput) (*authuc.AuthOutput, error)
}

func (s *stubSignupExec) Execute(ctx context.Context, in authuc.SignupInput) (*authuc.AuthOutput, error) {
	if s.fn == nil {
		return nil, nil
	}
	return s.fn(ctx, in)
}

type stubLoginExec struct {
	fn func(context.Context, authuc.LoginInput) (*authuc.AuthOutput, error)
}

func (s *stubLoginExec) Execute(ctx context.Context, in authuc.LoginInput) (*authuc.AuthOutput, error) {
	if s.fn == nil {
		return nil, nil
	}
	return s.fn(ctx, in)
}

type stubLogoutExec struct {
	fn func(context.Context, session.Token) error
}

func (s *stubLogoutExec) Execute(ctx context.Context, token session.Token) error {
	if s.fn == nil {
		return nil
	}
	return s.fn(ctx, token)
}

// --- stub user.User ---

type stubUser struct {
	user.User // methods the handlers do not call are left unimplemented

	id          uuid.UUID
	email       user.Email
	displayName string
}

func (u *stubUser) ID() uuid.UUID                              { return u.id }
func (u *stubUser) Email() user.Email                          { return u.email }
func (u *stubUser) DisplayName() string                        { return u.displayName }
func (u *stubUser) ComparePassword(_ user.LoginPassword) error { return nil }

func newStubUser(id uuid.UUID, email, displayName string) user.User {
	return &stubUser{id: id, email: user.Email(email), displayName: displayName}
}

// --- request helpers ---

func signupRequest(t *testing.T, email string) *http.Request {
	t.Helper()
	payload, err := json.Marshal(map[string]string{fieldEmail: email, fieldPassword: testPassword})
	if err != nil {
		t.Fatalf("marshal signup request: %v", err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/signup", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func loginRequest(t *testing.T, email string) *http.Request {
	t.Helper()
	payload, err := json.Marshal(map[string]string{fieldEmail: email, fieldPassword: testPassword})
	if err != nil {
		t.Fatalf("marshal login request: %v", err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/login", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func sessionCookieForRequest(value string) *http.Cookie {
	return &http.Cookie{
		Name:  testSessionCookieName,
		Value: value,
	}
}

// --- Signup tests ---

func TestAuthHandler_Signup_validInput_returns201_and_sets_cookie(t *testing.T) {
	fixedUserID := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	fixedToken := session.NewToken("signup-session-token")

	stub := &stubSignupExec{fn: func(_ context.Context, _ authuc.SignupInput) (*authuc.AuthOutput, error) {
		return &authuc.AuthOutput{
			User:         newStubUser(fixedUserID, "u@ex.com", "U"),
			SessionToken: fixedToken,
		}, nil
	}}
	h := handler.NewAuthHandler(stub, &stubLoginExec{}, &stubLogoutExec{}, testLogger)

	rec := httptest.NewRecorder()
	h.Signup(rec, signupRequest(t, "u@ex.com"))

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	hasCookie := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName && c.Value == fixedToken.String() {
			hasCookie = true
		}
	}
	if !hasCookie {
		t.Errorf("expected Set-Cookie: %s=%s", testSessionCookieName, fixedToken)
	}
}

func TestAuthHandler_Signup_validationError_returns400(t *testing.T) {
	stub := &stubSignupExec{fn: func(_ context.Context, _ authuc.SignupInput) (*authuc.AuthOutput, error) {
		return nil, &domain.ValidationError{Details: []domain.ValidationDetail{
			{Field: fieldEmail, Code: "INVALID_FORMAT", Message: "Invalid email format"},
		}}
	}}
	h := handler.NewAuthHandler(stub, &stubLoginExec{}, &stubLogoutExec{}, testLogger)

	rec := httptest.NewRecorder()
	h.Signup(rec, signupRequest(t, "bad"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["code"] != codeValidationError {
		t.Errorf("expected code VALIDATION_ERROR, got %v", body["code"])
	}
}

// json.Decoder stops after the first value, so data after the object must be
// rejected explicitly, like a body that is not JSON.
func TestAuthHandler_trailingDataAfterBody_returns400WithoutExecute(t *testing.T) {
	signup := &stubSignupExec{fn: func(context.Context, authuc.SignupInput) (*authuc.AuthOutput, error) {
		t.Error("Signup Execute() must not be called")
		return nil, errUnexpected
	}}
	login := &stubLoginExec{fn: func(context.Context, authuc.LoginInput) (*authuc.AuthOutput, error) {
		t.Error("Login Execute() must not be called")
		return nil, errUnexpected
	}}
	h := handler.NewAuthHandler(signup, login, &stubLogoutExec{}, testLogger)
	body := `{"email":"user@example.com","password":"` + testPassword + `"}xyz`

	for name, serve := range map[string]http.HandlerFunc{"signup": h.Signup, "login": h.Login} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/"+name, bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")

			serve(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			code, details := decodeErrorBody(t, rec)
			if code != codeValidationError || len(details) != 0 {
				t.Errorf("body = %s, want VALIDATION_ERROR without details", rec.Body.String())
			}
		})
	}
}

func TestAuthHandler_Signup_emailTaken_returns409(t *testing.T) {
	stub := &stubSignupExec{fn: func(_ context.Context, _ authuc.SignupInput) (*authuc.AuthOutput, error) {
		return nil, user.ErrEmailTaken
	}}
	h := handler.NewAuthHandler(stub, &stubLoginExec{}, &stubLogoutExec{}, testLogger)

	rec := httptest.NewRecorder()
	h.Signup(rec, signupRequest(t, "dup@ex.com"))

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rec.Code)
	}
}

func TestAuthHandler_Signup_internalError_returns500(t *testing.T) {
	stub := &stubSignupExec{fn: func(_ context.Context, _ authuc.SignupInput) (*authuc.AuthOutput, error) {
		return nil, errUnexpected
	}}
	h := handler.NewAuthHandler(stub, &stubLoginExec{}, &stubLogoutExec{}, testLogger)

	rec := httptest.NewRecorder()
	h.Signup(rec, signupRequest(t, "u@ex.com"))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestAuthHandler_Signup_responseBody_containsUserFields(t *testing.T) {
	fixedUserID := uuid.MustParse("eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee")

	stub := &stubSignupExec{fn: func(_ context.Context, _ authuc.SignupInput) (*authuc.AuthOutput, error) {
		return &authuc.AuthOutput{
			User:         newStubUser(fixedUserID, "body@ex.com", "Body"),
			SessionToken: session.NewToken("any-session-token"),
		}, nil
	}}
	h := handler.NewAuthHandler(stub, &stubLoginExec{}, &stubLogoutExec{}, testLogger)

	rec := httptest.NewRecorder()
	h.Signup(rec, signupRequest(t, "body@ex.com"))

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Email != "body@ex.com" {
		t.Errorf("unexpected email: %s", body.Email)
	}
}

// --- Login tests ---

func TestAuthHandler_Login_validCredentials_returns200_and_sets_cookie(t *testing.T) {
	fixedUserID := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	fixedToken := session.NewToken("login-session-token")

	stub := &stubLoginExec{fn: func(_ context.Context, _ authuc.LoginInput) (*authuc.AuthOutput, error) {
		return &authuc.AuthOutput{
			User:         newStubUser(fixedUserID, "u@ex.com", "U"),
			SessionToken: fixedToken,
		}, nil
	}}
	h := handler.NewAuthHandler(&stubSignupExec{}, stub, &stubLogoutExec{}, testLogger)

	rec := httptest.NewRecorder()
	h.Login(rec, loginRequest(t, "u@ex.com"))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	hasCookie := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName && c.Value == fixedToken.String() {
			hasCookie = true
		}
	}
	if !hasCookie {
		t.Errorf("expected Set-Cookie: %s=%s", testSessionCookieName, fixedToken)
	}
}

func TestAuthHandler_Login_wrongPassword_returns401(t *testing.T) {
	stub := &stubLoginExec{fn: func(_ context.Context, _ authuc.LoginInput) (*authuc.AuthOutput, error) {
		return nil, user.ErrPasswordMismatch
	}}
	h := handler.NewAuthHandler(&stubSignupExec{}, stub, &stubLogoutExec{}, testLogger)

	rec := httptest.NewRecorder()
	h.Login(rec, loginRequest(t, "u@ex.com"))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestAuthHandler_Login_unknownEmail_returns401(t *testing.T) {
	stub := &stubLoginExec{fn: func(_ context.Context, _ authuc.LoginInput) (*authuc.AuthOutput, error) {
		return nil, user.ErrUserNotFound
	}}
	h := handler.NewAuthHandler(&stubSignupExec{}, stub, &stubLogoutExec{}, testLogger)

	rec := httptest.NewRecorder()
	h.Login(rec, loginRequest(t, "no@ex.com"))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestAuthHandler_Login_internalError_returns500(t *testing.T) {
	stub := &stubLoginExec{fn: func(_ context.Context, _ authuc.LoginInput) (*authuc.AuthOutput, error) {
		return nil, errUnexpected
	}}
	h := handler.NewAuthHandler(&stubSignupExec{}, stub, &stubLogoutExec{}, testLogger)

	rec := httptest.NewRecorder()
	h.Login(rec, loginRequest(t, "u@ex.com"))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

// --- Logout tests ---

func TestAuthHandler_Logout_withValidCookie_returns204_and_clears_cookie(t *testing.T) {
	cookieToken := session.NewToken("logout-session-token")
	var deletedToken session.Token
	stub := &stubLogoutExec{fn: func(_ context.Context, token session.Token) error {
		deletedToken = token
		return nil
	}}
	h := handler.NewAuthHandler(&stubSignupExec{}, &stubLoginExec{}, stub, testLogger)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/logout", nil)
	req.AddCookie(sessionCookieForRequest(cookieToken.String()))
	rec := httptest.NewRecorder()
	h.Logout(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", rec.Code)
	}
	if deletedToken.String() != cookieToken.String() {
		t.Errorf("expected logout called with token %q, got %q", cookieToken.String(), deletedToken.String())
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName && (c.MaxAge < 0 || c.Value == "") {
			cleared = true
		}
	}
	if !cleared {
		t.Errorf("expected %s cookie to be cleared", testSessionCookieName)
	}
}

func TestAuthHandler_Logout_noCookie_returns401(t *testing.T) {
	h := handler.NewAuthHandler(&stubSignupExec{}, &stubLoginExec{}, &stubLogoutExec{}, testLogger)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/logout", nil)
	rec := httptest.NewRecorder()
	h.Logout(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestAuthHandler_Logout_executionError_returns500(t *testing.T) {
	stub := &stubLogoutExec{fn: func(_ context.Context, _ session.Token) error {
		return errInternal
	}}
	h := handler.NewAuthHandler(&stubSignupExec{}, &stubLoginExec{}, stub, testLogger)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/logout", nil)
	req.AddCookie(sessionCookieForRequest(uuid.New().String()))
	rec := httptest.NewRecorder()
	h.Logout(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

// --- GetMe tests ---

func TestAuthHandler_GetMe_withUserInContext_returns200_and_user_body(t *testing.T) {
	fixedUserID := uuid.MustParse("dddddddd-dddd-dddd-dddd-dddddddddddd")
	u := newStubUser(fixedUserID, "me@ex.com", "Me")

	h := handler.NewAuthHandler(&stubSignupExec{}, &stubLoginExec{}, &stubLogoutExec{}, testLogger)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/me", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.User, u))
	rec := httptest.NewRecorder()
	h.GetMe(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Email       string `json:"email"`
		DisplayName string `json:"displayName"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Email != "me@ex.com" {
		t.Errorf("expected email me@ex.com, got %s", body.Email)
	}
	if body.DisplayName != "Me" {
		t.Errorf("expected display name Me, got %s", body.DisplayName)
	}
}

func TestAuthHandler_GetMe_withoutUser_returns401(t *testing.T) {
	h := handler.NewAuthHandler(&stubSignupExec{}, &stubLoginExec{}, &stubLogoutExec{}, testLogger)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/me", nil)
	rec := httptest.NewRecorder()
	h.GetMe(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}
