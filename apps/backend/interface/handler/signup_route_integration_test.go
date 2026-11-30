//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func assertUserExistsInDB(t *testing.T, email string) {
	t.Helper()
	var count int
	err := routeTestPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM users WHERE email = $1", email).Scan(&count)
	if err != nil {
		t.Fatalf("query user: %v", err)
	}
	if count == 0 {
		t.Errorf("expected user with email %s to exist in DB", email)
	}
}

func TestRoute_Signup_validInput_creates_user_and_session_in_DB(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, signupRequest(t, "new@ex.com"))

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	assertUserExistsInDB(t, "new@ex.com")

	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("no session cookie")
	}
	assertSessionExistsInDB(t, sessionCookie.Value)
}

func TestRoute_Signup_errorCases(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	// pre-create user for duplicate test
	router.ServeHTTP(httptest.NewRecorder(), signupRequest(t, "dup@ex.com"))

	tests := []struct {
		name        string
		reqFn       func() *http.Request
		wantCode    int
		wantErrCode string
	}{
		{
			name: "invalid email returns 400 with validation error",
			reqFn: func() *http.Request {
				return postJSON(t, "/auth/signup", map[string]string{
					fieldEmail: "not-an-email", fieldPassword: testPassword,
				})
			},
			wantCode:    http.StatusBadRequest,
			wantErrCode: codeValidationError,
		},
		{
			name: "weak password returns 400 with validation error",
			reqFn: func() *http.Request {
				return postJSON(t, "/auth/signup", map[string]string{
					fieldEmail: "weak@ex.com", fieldPassword: "password",
				})
			},
			wantCode:    http.StatusBadRequest,
			wantErrCode: codeValidationError,
		},
		{
			name:     "duplicate email returns 409",
			reqFn:    func() *http.Request { return signupRequest(t, "dup@ex.com") },
			wantCode: http.StatusConflict,
		},
		{
			name: "invalid JSON returns 400",
			reqFn: func() *http.Request {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/signup",
					strings.NewReader("not json"))
				req.Header.Set("Content-Type", "application/json")
				return req
			},
			wantCode: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, tt.reqFn())
			if rec.Code != tt.wantCode {
				t.Fatalf("expected %d, got %d: %s", tt.wantCode, rec.Code, rec.Body.String())
			}
			if tt.wantErrCode != "" {
				var body map[string]any
				if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if body["code"] != tt.wantErrCode {
					t.Errorf("expected %s, got %v", tt.wantErrCode, body["code"])
				}
			}
		})
	}
}
