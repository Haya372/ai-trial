package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const resetRequestPath = "/auth/password-reset/requests"

type stubRequestPasswordResetExec struct {
	fn func(context.Context, authuc.RequestPasswordResetInput) error
}

func (s *stubRequestPasswordResetExec) Execute(ctx context.Context, in authuc.RequestPasswordResetInput) error {
	if s.fn == nil {
		return nil
	}
	return s.fn(ctx, in)
}

func resetRequest(t *testing.T, body string) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, resetRequestPath, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func serveResetRequest(
	t *testing.T, exec handler.RequestPasswordResetExecutor, body string,
) *httptest.ResponseRecorder {
	t.Helper()
	h := handler.NewPasswordResetHandler(exec, &stubResetPasswordExec{}, testLogger)
	rec := httptest.NewRecorder()
	h.RequestPasswordReset(rec, resetRequest(t, body))
	return rec
}

func TestPasswordResetHandler_RequestPasswordReset_accepted_returns202WithoutBody(t *testing.T) {
	var got authuc.RequestPasswordResetInput
	exec := &stubRequestPasswordResetExec{fn: func(_ context.Context, in authuc.RequestPasswordResetInput) error {
		got = in
		return nil
	}}

	rec := serveResetRequest(t, exec, `{"email":"user@example.com"}`)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
	if got.Email != "user@example.com" {
		t.Errorf("Execute() email = %q, want %q", got.Email, "user@example.com")
	}
}

func TestPasswordResetHandler_RequestPasswordReset_undecodableBody_returns400WithoutDetails(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"malformed JSON", `{`},
		{caseTrailingData, `{"email":"user@example.com"}xyz`},
		// net/mail.ParseAddress rejects it while decoding the OpenAPI email format.
		{"unparsable email", `{"email":"not-an-email"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exec := &stubRequestPasswordResetExec{fn: func(context.Context, authuc.RequestPasswordResetInput) error {
				t.Fatal("Execute() must not be called")
				return nil
			}}

			rec := serveResetRequest(t, exec, tt.body)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			code, details := decodeErrorBody(t, rec)
			if code != codeValidationError {
				t.Errorf("code = %q, want %s", code, codeValidationError)
			}
			if len(details) != 0 {
				t.Errorf("details = %v, want none", details)
			}
		})
	}
}

func TestPasswordResetHandler_RequestPasswordReset_validationError_returns400WithDetails(t *testing.T) {
	exec := &stubRequestPasswordResetExec{fn: func(context.Context, authuc.RequestPasswordResetInput) error {
		return &domain.ValidationError{Details: []domain.ValidationDetail{
			{Field: fieldEmail, Code: user.CodeInvalidEmailFormat, Message: "invalid email format"},
		}}
	}}

	rec := serveResetRequest(t, exec, `{"email":"a@b"}`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	code, details := decodeErrorBody(t, rec)
	if code != codeValidationError {
		t.Errorf("code = %q, want %s", code, codeValidationError)
	}
	if len(details) != 1 || details[0]["field"] != fieldEmail || details[0]["code"] != user.CodeInvalidEmailFormat {
		t.Errorf("details = %v, want one email %s", details, user.CodeInvalidEmailFormat)
	}
}

func TestPasswordResetHandler_RequestPasswordReset_internalError_returns500(t *testing.T) {
	exec := &stubRequestPasswordResetExec{fn: func(context.Context, authuc.RequestPasswordResetInput) error {
		return errInternal
	}}

	rec := serveResetRequest(t, exec, `{"email":"user@example.com"}`)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if code, _ := decodeErrorBody(t, rec); code != "INTERNAL_ERROR" {
		t.Errorf("code = %q, want INTERNAL_ERROR", code)
	}
}

const resetPath = "/auth/password-reset"

type stubResetPasswordExec struct {
	fn func(context.Context, authuc.ResetPasswordInput) error
}

func (s *stubResetPasswordExec) Execute(ctx context.Context, in authuc.ResetPasswordInput) error {
	if s.fn == nil {
		return nil
	}
	return s.fn(ctx, in)
}

func serveReset(t *testing.T, exec handler.ResetPasswordExecutor, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := handler.NewPasswordResetHandler(&stubRequestPasswordResetExec{}, exec, testLogger)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, resetPath, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ResetPassword(rec, req)
	return rec
}

func TestPasswordResetHandler_ResetPassword_success_returns204WithoutBodyOrCookie(t *testing.T) {
	var got authuc.ResetPasswordInput
	exec := &stubResetPasswordExec{fn: func(_ context.Context, in authuc.ResetPasswordInput) error {
		got = in
		return nil
	}}

	rec := serveReset(t, exec, `{"token":"tok","password":"SecurePass1!"}`)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
	if c := rec.Header().Get("Set-Cookie"); c != "" {
		t.Errorf("Set-Cookie = %q, want none", c)
	}
	if got.Token != "tok" || got.Password != "SecurePass1!" {
		t.Errorf("Execute() input = %+v, want token tok and the password", got)
	}
}

func TestPasswordResetHandler_ResetPassword_malformedJSON_returns400WithoutDetails(t *testing.T) {
	for name, body := range map[string]string{
		caseMalformed:    `{`,
		caseTrailingData: `{"token":"tok","password":"SecurePass1!"}xyz`,
	} {
		t.Run(name, func(t *testing.T) {
			exec := &stubResetPasswordExec{fn: func(context.Context, authuc.ResetPasswordInput) error {
				t.Fatal("Execute() must not be called")
				return nil
			}}

			rec := serveReset(t, exec, body)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			code, details := decodeErrorBody(t, rec)
			if code != codeValidationError {
				t.Errorf("code = %q, want %s", code, codeValidationError)
			}
			if len(details) != 0 {
				t.Errorf("details = %v, want none", details)
			}
		})
	}
}

func TestPasswordResetHandler_ResetPassword_validationError_returns400WithDetails(t *testing.T) {
	exec := &stubResetPasswordExec{fn: func(context.Context, authuc.ResetPasswordInput) error {
		return &domain.ValidationError{Details: []domain.ValidationDetail{
			{Field: fieldPassword, Code: user.CodePasswordTooShort, Message: "too short"},
		}}
	}}

	rec := serveReset(t, exec, `{"token":"tok","password":"short"}`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	code, details := decodeErrorBody(t, rec)
	if code != codeValidationError {
		t.Errorf("code = %q, want %s", code, codeValidationError)
	}
	if len(details) != 1 || details[0]["field"] != fieldPassword || details[0]["code"] != user.CodePasswordTooShort {
		t.Errorf("details = %v, want one password %s", details, user.CodePasswordTooShort)
	}
}

func TestPasswordResetHandler_ResetPassword_invalidToken_returns410WithSameMessage(t *testing.T) {
	messages := make([]string, 0, 2)
	for _, tokenErr := range []error{
		passwordresettoken.ErrPasswordResetTokenNotFound,
		passwordresettoken.ErrPasswordResetTokenExpired,
	} {
		exec := &stubResetPasswordExec{fn: func(context.Context, authuc.ResetPasswordInput) error {
			return tokenErr
		}}

		rec := serveReset(t, exec, `{"token":"tok","password":"SecurePass1!"}`)

		if rec.Code != http.StatusGone {
			t.Fatalf("%v: status = %d, want 410", tokenErr, rec.Code)
		}
		var body struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.Code != codeGone {
			t.Errorf("%v: code = %q, want GONE", tokenErr, body.Code)
		}
		messages = append(messages, body.Message)
	}
	if messages[0] == "" || messages[0] != messages[1] {
		t.Errorf("messages = %q, want the same non-empty message", messages)
	}
}

func TestPasswordResetHandler_ResetPassword_internalError_returns500(t *testing.T) {
	exec := &stubResetPasswordExec{fn: func(context.Context, authuc.ResetPasswordInput) error {
		return errInternal
	}}

	rec := serveReset(t, exec, `{"token":"tok","password":"SecurePass1!"}`)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if code, _ := decodeErrorBody(t, rec); code != "INTERNAL_ERROR" {
		t.Errorf("code = %q, want INTERNAL_ERROR", code)
	}
}
