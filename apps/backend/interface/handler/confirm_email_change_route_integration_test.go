//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

const routeTestEmailChangePath = "/auth/email-change"

type emailChangeResult struct {
	code int
	body string
}

func postEmailChange(t *testing.T, router *chi.Mux, token string) emailChangeResult {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, postJSON(t, routeTestEmailChangePath, map[string]string{"token": token}))
	return emailChangeResult{code: rec.Code, body: rec.Body.String()}
}

// issueRouteTestEmailChange stores a link changing the address of the user
// registered with email to newEmail, issued at issuedAt, and returns its
// plaintext token.
func issueRouteTestEmailChange(t *testing.T, email, newEmail string, issuedAt time.Time) string {
	t.Helper()
	ids := queryStrings(t, "SELECT id::text FROM users WHERE email = $1", email)
	if len(ids) != 1 {
		t.Fatalf("users with email %q = %d, want 1", email, len(ids))
	}
	req, token, err := emailchangerequest.Issue(uuid.MustParse(ids[0]), newEmail, issuedAt)
	if err != nil {
		t.Fatalf("issue email change request: %v", err)
	}
	repo := repository.NewEmailChangeRequestRepository(routeTestPool, testTracerProvider)
	if err := db.NewPgxTxManager(routeTestPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.Create(ctx, req)
	}); err != nil {
		t.Fatalf("store email change request: %v", err)
	}
	return token.String()
}

func userEmailCount(t *testing.T, email string) int {
	t.Helper()
	return len(queryStrings(t, "SELECT id::text FROM users WHERE email = $1", email))
}

type emailChangeError struct {
	code, message, detailCode string
}

func decodeEmailChangeError(t *testing.T, res emailChangeResult) emailChangeError {
	t.Helper()
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details []struct {
			Code string `json:"code"`
		} `json:"details"`
	}
	if err := json.Unmarshal([]byte(res.body), &body); err != nil {
		t.Fatalf("decode body %q: %v", res.body, err)
	}
	got := emailChangeError{code: body.Code, message: body.Message}
	if len(body.Details) > 0 {
		got.detailCode = body.Details[0].Code
	}
	return got
}

func TestRoute_ConfirmEmailChange_validToken_changesEmailAndNotifiesPreviousAddress(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, newEmail, bystander = "before@ex.com", "after@ex.com", "change-bystander@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	signupAndGetCookie(t, router, bystander)
	requestResetToken(t, router, email)
	requestResetToken(t, router, bystander)
	insertRouteTestLinkRequest(t, getUserIDFromCookie(t, router, cookie), email, time.Now())
	insertRouteTestEmailChangeRequest(t, bystander)
	token := issueRouteTestEmailChange(t, email, newEmail, time.Now())

	res := postEmailChange(t, router, token)

	if res.code != http.StatusNoContent || res.body != "" {
		t.Fatalf("response = %d %q, want 204 with no body", res.code, res.body)
	}
	if userEmailCount(t, email) != 0 || userEmailCount(t, newEmail) != 1 {
		t.Errorf("users with the old/new email = %d/%d, want 0/1",
			userEmailCount(t, email), userEmailCount(t, newEmail))
	}
	recipients := queryStrings(t, `
		SELECT n.recipient_email FROM email_notifications n JOIN users u ON u.id = n.user_id
		WHERE u.email = $1 AND n.kind = 'email_change_notification'`, newEmail)
	if len(recipients) != 1 || recipients[0] != email {
		t.Errorf("change notification recipients = %v, want [%s]", recipients, email)
	}
	if n := emailChangeRequestCount(t, newEmail); n != 0 {
		t.Errorf("email change requests = %d, want 0", n)
	}
	if hashes := storedResetTokenHashes(t, newEmail); len(hashes) != 0 {
		t.Errorf("reset tokens = %d, want 0", len(hashes))
	}
	if n := len(queryStrings(t, `
		SELECT r.token_hash FROM sso_link_requests r JOIN users u ON u.id = r.user_id
		WHERE u.email = $1`, newEmail)); n != 0 {
		t.Errorf("sso link requests = %d, want 0", n)
	}
	if n := emailChangeRequestCount(t, bystander); n != 1 {
		t.Errorf("other user's email change requests = %d, want 1 unchanged", n)
	}
	if hashes := storedResetTokenHashes(t, bystander); len(hashes) != 1 {
		t.Errorf("other user's reset tokens = %d, want 1 unchanged", len(hashes))
	}
	assertSessionExistsInDB(t, cookie.Value)
}

func TestRoute_ConfirmEmailChange_emptyToken_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	if res := postEmailChange(t, router, ""); res.code != http.StatusBadRequest {
		t.Errorf("status = %d %s, want 400", res.code, res.body)
	}
}

func TestRoute_ConfirmEmailChange_invalidLink_returns410WithSameMessage(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "gone-change@ex.com"
	signupAndGetCookie(t, router, email)

	messages := map[string]string{}
	gone := func(name, token string) {
		t.Helper()
		res := postEmailChange(t, router, token)
		if res.code != http.StatusGone {
			t.Fatalf("%s: status = %d %s, want 410", name, res.code, res.body)
		}
		got := decodeEmailChangeError(t, res)
		if got.code != codeGone {
			t.Errorf("%s: code = %q, want GONE", name, got.code)
		}
		messages[name] = got.message
	}

	gone("unknown", "unknown-token")

	used := issueRouteTestEmailChange(t, email, "used@ex.com", time.Now())
	if res := postEmailChange(t, router, used); res.code != http.StatusNoContent {
		t.Fatalf("first confirmation: %d %s", res.code, res.body)
	}
	gone("used", used)

	// Exactly 24 hours after issue counts as expired (SPEC-014).
	expired := issueRouteTestEmailChange(t, "used@ex.com", "expired@ex.com",
		time.Now().Add(-emailchangerequest.ExpiryDuration))
	gone("expired", expired)
	execRouteTestSQL(t, "DELETE FROM email_change_requests")

	withdrawn := issueRouteTestEmailChange(t, "used@ex.com", "withdrawn@ex.com", time.Now())
	execRouteTestSQL(t, "DELETE FROM users WHERE email = $1", "used@ex.com")
	gone("withdrawn", withdrawn)

	for name, msg := range messages {
		if msg != messages["unknown"] {
			t.Errorf("%s message = %q, want the same as unknown %q", name, msg, messages["unknown"])
		}
	}
}

func TestRoute_ConfirmEmailChange_newEmailTakenByAnotherAccount_returns409AndInvalidatesLink(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "taken-change@ex.com"
	signupAndGetCookie(t, router, email)
	token := issueRouteTestEmailChange(t, email, "Owner@ex.com", time.Now())
	// Registered after the request, differing only in case.
	signupAndGetCookie(t, router, "owner@ex.com")

	res := postEmailChange(t, router, token)

	if res.code != http.StatusConflict {
		t.Fatalf("status = %d %s, want 409", res.code, res.body)
	}
	if got := decodeEmailChangeError(t, res); got.code != codeConflict || got.detailCode != "EMAIL_TAKEN" {
		t.Errorf("code/detail = %q/%q, want CONFLICT/EMAIL_TAKEN", got.code, got.detailCode)
	}
	if userEmailCount(t, email) != 1 {
		t.Error("the email must not change")
	}
	if n := emailChangeRequestCount(t, email); n != 0 {
		t.Errorf("email change requests = %d, want 0: the link must be invalidated", n)
	}
	if again := postEmailChange(t, router, token); again.code != http.StatusGone {
		t.Errorf("second confirmation = %d, want 410", again.code)
	}
}
