package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	accountuc "github.com/Haya372/ai-trial/backend/usecase/account"
)

const testAccountPath = "/auth/me/account"

type stubGetAccountExec struct {
	fn func(context.Context, session.Session) (accountuc.GetAccountOutput, error)
}

func (s *stubGetAccountExec) Execute(ctx context.Context, sess session.Session) (accountuc.GetAccountOutput, error) {
	return s.fn(ctx, sess)
}

// getAccount calls the handler the way RequireAuth does, with a session in
// the context unless sess is nil.
func getAccount(
	t *testing.T, sess session.Session, out accountuc.GetAccountOutput, err error,
) *httptest.ResponseRecorder {
	t.Helper()
	exec := &stubGetAccountExec{fn: func(_ context.Context, got session.Session) (accountuc.GetAccountOutput, error) {
		if got != sess {
			t.Errorf("session = %v, want %v", got, sess)
		}
		return out, err
	}}
	ctx := t.Context()
	if sess != nil {
		ctx = context.WithValue(ctx, ctxkey.Session, sess)
	}
	rec := httptest.NewRecorder()
	handler.NewAccountHandler(exec, testLogger).
		GetAccount(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, testAccountPath, nil))
	return rec
}

func newAccountTestSession(t *testing.T) session.Session {
	t.Helper()
	return sessiontest.New(t, uuid.New(), uuid.New(), time.Now().Add(time.Hour))
}

func assertJSONBody(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	var got, wantValue any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("decode want: %v", err)
	}
	if !reflect.DeepEqual(got, wantValue) {
		t.Errorf("body = %s, want %s", rec.Body.String(), want)
	}
}

func TestAccountHandler_GetAccount_fullAccount_returnsAllFieldsInUTC(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	until := time.Date(2026, 12, 11, 19, 10, 0, 0, jst)
	rec := getAccount(t, newAccountTestSession(t), accountuc.GetAccountOutput{
		Account: accountuc.AccountReadModel{
			ID:          uuid.MustParse("dddddddd-dddd-dddd-dddd-dddddddddddd"),
			Email:       testAliceEmail,
			DisplayName: "Account Owner",
			HasPassword: true,
			Identities: []accountuc.IdentityReadModel{
				{Provider: testSSOProvider, LinkedAt: time.Date(2026, 12, 1, 18, 0, 0, 0, jst)},
			},
			TwoFactor: &accountuc.TwoFactorReadModel{
				EnabledAt:             time.Date(2026, 12, 2, 18, 0, 0, 0, jst),
				RecoveryCodeRemaining: 3,
			},
		},
		ReauthenticatedUntil: &until,
		SessionIssuedVia:     session.IssuedViaSSO,
	}, nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	assertJSONBody(t, rec, `{
		"id": "dddddddd-dddd-dddd-dddd-dddddddddddd",
		"email": "alice@example.com",
		"displayName": "Account Owner",
		"hasPassword": true,
		"identities": [{"provider": "mock", "linkedAt": "2026-12-01T09:00:00Z"}],
		"reauthenticatedUntil": "2026-12-11T10:10:00Z",
		"twoFactor": {"enabled": true, "enabledAt": "2026-12-02T09:00:00Z", "recoveryCodeRemaining": 3},
		"sessionIssuedVia": "sso"
	}`)
}

func TestAccountHandler_GetAccount_minimalAccount_returnsEmptyArrayAndOmitsOptionalFields(t *testing.T) {
	rec := getAccount(t, newAccountTestSession(t), accountuc.GetAccountOutput{
		Account: accountuc.AccountReadModel{
			ID:          uuid.MustParse("dddddddd-dddd-dddd-dddd-dddddddddddd"),
			Email:       testAliceEmail,
			DisplayName: "Account Owner",
		},
		SessionIssuedVia: session.IssuedViaPassword,
	}, nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	assertJSONBody(t, rec, `{
		"id": "dddddddd-dddd-dddd-dddd-dddddddddddd",
		"email": "alice@example.com",
		"displayName": "Account Owner",
		"hasPassword": false,
		"identities": [],
		"twoFactor": {"enabled": false},
		"sessionIssuedVia": "password"
	}`)
}

// The IdP's email is stored as long as user.NewEmail accepts it, which is
// looser than net/mail.
func TestAccountHandler_GetAccount_storedEmailRejectedByNetMail_returnsItAsIs(t *testing.T) {
	const raw = "a..b@example.com"
	email, err := user.NewEmail(raw)
	if err != nil {
		t.Fatalf("user.NewEmail(%q): %v", raw, err)
	}
	rec := getAccount(t, newAccountTestSession(t), accountuc.GetAccountOutput{
		Account: accountuc.AccountReadModel{Email: string(email)},
	}, nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Email != raw {
		t.Errorf("email = %q, want %q", body.Email, raw)
	}
}

func TestAccountHandler_GetAccount_errors(t *testing.T) {
	cases := []struct {
		name       string
		sess       session.Session
		err        error
		wantStatus int
		wantBody   string
	}{
		{
			"no session in context", nil, nil, http.StatusUnauthorized,
			`{"code": "UNAUTHORIZED", "message": "Authentication required"}`,
		},
		{
			"user deleted after the session was resolved", newAccountTestSession(t), user.ErrUserNotFound,
			http.StatusUnauthorized, `{"code": "UNAUTHORIZED", "message": "Authentication required"}`,
		},
		{
			"unexpected error", newAccountTestSession(t), errInternal, http.StatusInternalServerError,
			`{"code": "INTERNAL_ERROR", "message": "Internal server error"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := getAccount(t, tc.sess, accountuc.GetAccountOutput{}, tc.err)
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			assertJSONBody(t, rec, tc.wantBody)
		})
	}
}

func TestAccountHandler_GetAccount_errors_logUserID(t *testing.T) {
	for _, execErr := range []error{user.ErrUserNotFound, errInternal} {
		t.Run(execErr.Error(), func(t *testing.T) {
			sess := newAccountTestSession(t)
			exec := &stubGetAccountExec{fn: func(context.Context, session.Session) (accountuc.GetAccountOutput, error) {
				return accountuc.GetAccountOutput{}, execErr
			}}
			logger, logs := newBufferLogger()
			ctx := context.WithValue(t.Context(), ctxkey.Session, sess)

			handler.NewAccountHandler(exec, logger).GetAccount(
				httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, testAccountPath, nil))

			var entry map[string]any
			if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
				t.Fatalf("decode log %q: %v", logs.String(), err)
			}
			if entry["user_id"] != sess.UserID().String() {
				t.Errorf("user_id = %v, want %v; log: %s", entry["user_id"], sess.UserID(), logs.String())
			}
		})
	}
}
