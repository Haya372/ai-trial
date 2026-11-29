package handler_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain"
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
	h := handler.NewPasswordResetHandler(exec, testLogger)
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
