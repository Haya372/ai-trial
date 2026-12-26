//go:build integration

package handler_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	domaineventshare "github.com/Haya372/ai-trial/backend/domain/eventshare"
	"github.com/Haya372/ai-trial/backend/domain/service/occurrencetarget"
	"github.com/Haya372/ai-trial/backend/domain/service/ownedevent"
	"github.com/Haya372/ai-trial/backend/domain/service/seriesexclusion"
	"github.com/Haya372/ai-trial/backend/domain/service/validshare"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/infrastructure/twofactorcrypto"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	eventuc "github.com/Haya372/ai-trial/backend/usecase/event"
	eventsubscriptionuc "github.com/Haya372/ai-trial/backend/usecase/eventsubscription"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
	taguc "github.com/Haya372/ai-trial/backend/usecase/tag"
	twofactoruc "github.com/Haya372/ai-trial/backend/usecase/twofactor"
)

const (
	routeTestSeriesTitle = "Daily series"
	routeTestEditedTitle = "Edited"
	routeTestTagIndigo   = "indigo"
)

var testTracerProvider trace.TracerProvider = tracenoop.NewTracerProvider()
var testMeterProvider = noop.NewMeterProvider()

var routeTestPool *pgxpool.Pool

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

// runTests holds the setup so that its deferred cleanup runs before
// TestMain exits: os.Exit skips deferred calls.
func runTests(m *testing.M) int {
	ctx := context.Background()

	c, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithDatabase("testdb"),
		tcpostgres.WithUsername("test"),
		tcpostgres.WithPassword("test"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		panic("start postgres container: " + err.Error())
	}
	defer func() {
		if err := c.Terminate(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "terminate postgres container: %v\n", err)
		}
	}()

	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		panic("get connection string: " + err.Error())
	}

	routeTestPool, err = db.NewPool(ctx, dsn)
	if err != nil {
		panic("connect to postgres: " + err.Error())
	}
	defer routeTestPool.Close()

	migrateDSN := strings.Replace(dsn, "postgres://", "pgx5://", 1)
	mg, err := migrate.New("file://../../db/migrations", migrateDSN)
	if err != nil {
		panic("create migrate: " + err.Error())
	}
	if err := mg.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		panic("migrate up: " + err.Error())
	}

	return m.Run()
}

func buildRouteTestRouter() *chi.Mux {
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	txMgr := db.NewPgxTxManager(routeTestPool)

	signup := authuc.NewSignupCommand(userRepo, sessRepo, txMgr, usecase.RealClock{})
	login := newRouteTestLoginCommand(userRepo, sessRepo, txMgr)
	logout := authuc.NewLogoutCommand(sessRepo, txMgr)
	requestReset := newRouteTestRequestPasswordResetCommand(userRepo, txMgr)
	changeRepo := repository.NewEmailChangeRequestRepository(routeTestPool, testTracerProvider)
	challengeRepo := repository.NewTwoFactorChallengeRepository(routeTestPool, testTracerProvider)
	resetPassword := authuc.NewResetPasswordCommand(
		userRepo, repository.NewPasswordResetTokenRepository(routeTestPool, testTracerProvider), sessRepo,
		changeRepo, challengeRepo, txMgr, usecase.RealClock{},
	)

	auth := handler.NewAuthHandler(signup, login, logout, testMeterProvider, testLogger)
	pwReset := handler.NewPasswordResetHandler(requestReset, resetPassword, testLogger)
	linkRepo := repository.NewSSOLinkRequestRepository(routeTestPool, testTracerProvider)
	idRepo := repository.NewUserIdentityRepository(routeTestPool, testTracerProvider)
	linkIdentity := newRouteTestLinkIdentityCommand(userRepo, sessRepo, linkRepo, idRepo, txMgr)
	ssoLink := handler.NewSSOLinkHandler(
		ssouc.NewGetCurrentLinkQuery(
			repository.NewSSOLinkQueryRepository(routeTestPool, testTracerProvider), usecase.RealClock{},
		),
		ssouc.NewCancelLinkCommand(linkRepo, txMgr),
		linkIdentity,
		testMeterProvider,
		testLogger,
	)

	reauth := handler.NewReauthenticationHandler(
		newRouteTestReauthenticatePasswordCommand(userRepo, sessRepo, txMgr), testMeterProvider, testLogger,
	)
	templates, origin := newRouteTestEmailDeps()
	notifRepo := repository.NewEmailNotificationRepository(routeTestPool, testLogger, testTracerProvider)
	password := handler.NewPasswordHandler(
		authuc.NewChangePasswordCommand(
			userRepo, sessRepo, changeRepo, challengeRepo, notifRepo, txMgr, usecase.RealClock{}, templates, origin,
		),
		authuc.NewSetupPasswordCommand(userRepo, sessRepo, changeRepo, challengeRepo, txMgr, usecase.RealClock{}),
		testMeterProvider, testLogger,
	)
	emailChange := handler.NewEmailChangeHandler(
		authuc.NewRequestEmailChangeCommand(
			userRepo, sessRepo, changeRepo, notifRepo, newMemoryLimiter(), txMgr, usecase.RealClock{}, templates, origin,
			testLogger,
		),
		authuc.NewConfirmEmailChangeCommand(
			userRepo, changeRepo, repository.NewPasswordResetTokenRepository(routeTestPool, testTracerProvider),
			linkRepo, notifRepo, txMgr, usecase.RealClock{}, templates,
		),
		testMeterProvider, testLogger,
	)
	providers := ssouc.NewIdentityProviderRegistry(map[string]ssouc.IdentityProvider{routeTestIdentityProvider: nil})
	identity := handler.NewIdentityHandler(
		ssouc.NewUnlinkIdentityCommand(providers, userRepo, sessRepo, idRepo, txMgr, usecase.RealClock{}),
		providers, testMeterProvider, testLogger,
	)

	twoFactor := handler.NewTwoFactorHandler(
		twofactoruc.NewStartRegistrationCommand(
			userRepo, sessRepo,
			repository.NewTwoFactorCredentialRepository(routeTestPool, testTracerProvider),
			repository.NewTotpRegistrationRepository(routeTestPool, testTracerProvider),
			routeTestCipher, txMgr, usecase.RealClock{},
		),
		newRouteTestEnableTwoFactorCommand(userRepo, notifRepo, txMgr),
		nil,
		newRouteTestDisableTwoFactorCommand(userRepo, notifRepo, txMgr),
		testMeterProvider, testLogger,
	)

	twoFactorLogin := handler.NewTwoFactorLoginHandler(
		newRouteTestCompleteTwoFactorLoginCommand(userRepo, sessRepo, notifRepo, txMgr), testMeterProvider, testLogger,
	)

	r := chi.NewRouter()
	r.Post("/auth/signup", auth.Signup)
	r.Post("/auth/login", auth.Login)
	r.Post(twoFactorLoginPath, twoFactorLogin.CompleteLogin)
	r.Post("/auth/email-change", emailChange.ConfirmEmailChange)
	r.Post("/auth/password-reset", pwReset.ResetPassword)
	r.Post("/auth/password-reset/requests", pwReset.RequestPasswordReset)
	r.Get("/auth/sso/links/current", ssoLink.GetCurrentLink)
	r.Post("/auth/sso/links/current", ssoLink.CompleteLink)
	r.Delete("/auth/sso/links/current", ssoLink.CancelLink)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).Post("/auth/logout", auth.Logout)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).Get("/auth/me", auth.GetMe)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).Post(reauthPath, reauth.ReauthenticateWithPassword)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).Post(changePasswordPath, password.ChangePassword)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).Post(setupPasswordPath, password.SetupPassword)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).
		Post(emailChangeRequestsPath, emailChange.RequestEmailChange)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).Delete("/auth/me", handler.NewWithdrawalHandler(
		authuc.NewWithdrawAccountCommand(userRepo, sessRepo, txMgr, usecase.RealClock{}), testMeterProvider, testLogger,
	).WithdrawAccount)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).
		Delete("/auth/me/identities/{provider}", identity.UnlinkIdentity)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).
		Post(startRegistrationPath, twoFactor.StartRegistration)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).Post(twoFactorPath, twoFactor.EnableTwoFactor)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).Delete(twoFactorPath, twoFactor.DisableTwoFactor)
	return r
}

// routeTestCipher lets a test decrypt what the route stored.
var routeTestCipher = twofactortest.Cipher{Current: 1}

// routeTestTwoFactorKeys is one 32-byte master key generation, so the route
// tests encrypt and hash with the real algorithms (ADR-051, ADR-052).
var routeTestTwoFactorKeys = sync.OnceValues(func() (twofactorcrypto.MasterKeys, error) {
	return twofactorcrypto.ParseMasterKeys(
		"1:" + base64.RawURLEncoding.EncodeToString([]byte("route-test-two-factor-master-key")),
	)
})

// routeTestHasher hashes the recovery codes that enabling issues, so a test
// can look a returned code up in storage.
var routeTestHasher = twofactortest.Hasher{Current: 1}

// newRouteTestEnableTwoFactorCommand uses routeTestCipher, which starting a
// registration encrypts with, so it can decrypt what the start route stored.
func newRouteTestEnableTwoFactorCommand(
	userRepo user.Repository, notifRepo emailnotification.Repository, txMgr usecase.TransactionManager,
) *twofactoruc.EnableCommand {
	templates, origin := newRouteTestEmailDeps()
	return twofactoruc.NewEnableCommand(
		userRepo,
		repository.NewTwoFactorCredentialRepository(routeTestPool, testTracerProvider),
		repository.NewTotpRegistrationRepository(routeTestPool, testTracerProvider),
		notifRepo, routeTestCipher, routeTestHasher, templates, origin, txMgr, usecase.RealClock{},
	)
}

func newRouteTestDisableTwoFactorCommand(
	userRepo user.Repository, notifRepo emailnotification.Repository, txMgr usecase.TransactionManager,
) *authuc.DisableTwoFactorCommand {
	keys, err := routeTestTwoFactorKeys()
	if err != nil {
		panic("parse two-factor master keys: " + err.Error())
	}
	templates, origin := newRouteTestEmailDeps()
	return authuc.NewDisableTwoFactorCommand(authuc.DisableTwoFactorDeps{
		Users:         userRepo,
		Credentials:   repository.NewTwoFactorCredentialRepository(routeTestPool, testTracerProvider),
		Registrations: repository.NewTotpRegistrationRepository(routeTestPool, testTracerProvider),
		Challenges:    repository.NewTwoFactorChallengeRepository(routeTestPool, testTracerProvider),
		Notifications: notifRepo, Tx: txMgr, Clock: usecase.RealClock{}, Templates: templates, Origin: origin,
		Cipher: twofactorcrypto.NewSecretCipher(keys), Hasher: twofactorcrypto.NewRecoveryCodeHasher(keys),
	})
}

func newRouteTestCompleteTwoFactorLoginCommand(
	userRepo user.Repository, sessRepo session.Repository, notifRepo emailnotification.Repository,
	txMgr usecase.TransactionManager,
) *authuc.CompleteTwoFactorLoginCommand {
	keys, err := routeTestTwoFactorKeys()
	if err != nil {
		panic("parse two-factor master keys: " + err.Error())
	}
	templates, origin := newRouteTestEmailDeps()
	return authuc.NewCompleteTwoFactorLoginCommand(authuc.CompleteTwoFactorLoginDeps{
		Users: userRepo, Sessions: sessRepo, Notifications: notifRepo,
		Credentials: repository.NewTwoFactorCredentialRepository(routeTestPool, testTracerProvider),
		Challenges:  repository.NewTwoFactorChallengeRepository(routeTestPool, testTracerProvider),
		Tx:          txMgr, Clock: usecase.RealClock{}, Templates: templates, Origin: origin,
		Cipher: twofactorcrypto.NewSecretCipher(keys), Hasher: twofactorcrypto.NewRecoveryCodeHasher(keys),
	})
}

// routeTestIdentityProvider is the only provider registered in the route test
// router. Its IdentityProvider is nil: unlinking only checks registration.
const routeTestIdentityProvider = "mock"

const routeTestWebAppOrigin = "http://localhost:5173"

func newRouteTestEmailDeps() (emailnotification.TemplateRegistry, authuc.WebAppOrigin) {
	templates, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		panic("build template registry: " + err.Error())
	}
	origin, err := authuc.NewWebAppOrigin(routeTestWebAppOrigin)
	if err != nil {
		panic("build web app origin: " + err.Error())
	}
	return templates, origin
}

func newRouteTestLoginCommand(
	userRepo user.Repository, sessRepo session.Repository, txMgr usecase.TransactionManager,
) *authuc.LoginCommand {
	templates, origin := newRouteTestEmailDeps()
	notifRepo := repository.NewEmailNotificationRepository(routeTestPool, testLogger, testTracerProvider)
	return authuc.NewLoginCommand(authuc.LoginDeps{
		Users: userRepo, Sessions: sessRepo, Notifications: notifRepo,
		Credentials: repository.NewTwoFactorCredentialRepository(routeTestPool, testTracerProvider),
		Challenges:  repository.NewTwoFactorChallengeRepository(routeTestPool, testTracerProvider),
		Tx:          txMgr, Clock: usecase.RealClock{}, Templates: templates, Origin: origin,
	})
}

func newRouteTestReauthenticatePasswordCommand(
	userRepo user.Repository, sessRepo session.Repository, txMgr usecase.TransactionManager,
) *authuc.ReauthenticatePasswordCommand {
	templates, origin := newRouteTestEmailDeps()
	notifRepo := repository.NewEmailNotificationRepository(routeTestPool, testLogger, testTracerProvider)
	return authuc.NewReauthenticatePasswordCommand(
		userRepo, sessRepo, notifRepo, txMgr, usecase.RealClock{}, templates, origin,
	)
}

func newRouteTestRequestPasswordResetCommand(
	userRepo user.Repository, txMgr usecase.TransactionManager,
) *authuc.RequestPasswordResetCommand {
	templates, origin := newRouteTestEmailDeps()
	notifRepo := repository.NewEmailNotificationRepository(routeTestPool, testLogger, testTracerProvider)
	tokenRepo := repository.NewPasswordResetTokenRepository(routeTestPool, testTracerProvider)
	return authuc.NewRequestPasswordResetCommand(
		userRepo, tokenRepo, notifRepo, txMgr, usecase.RealClock{}, templates, origin,
	)
}

func setupRouteTest(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		_, err := routeTestPool.Exec(context.Background(), "TRUNCATE TABLE sessions, users RESTART IDENTITY CASCADE")
		if err != nil {
			t.Errorf("truncate tables: %v", err)
		}
	})
}

// sessionRowCount counts sessions stored for a cookie value. The DB holds only
// the token hash (ADR-033), so the cookie value is hashed before lookup.
func sessionRowCount(t *testing.T, cookieValue string) int {
	t.Helper()
	var count int
	err := routeTestPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM sessions WHERE token_hash = $1",
		session.NewToken(cookieValue).Hash().String()).Scan(&count)
	if err != nil {
		t.Fatalf("query session: %v", err)
	}
	return count
}

func assertSessionIssuedViaSSO(t *testing.T, cookieValue string) {
	t.Helper()
	var got string
	err := routeTestPool.QueryRow(context.Background(),
		"SELECT issued_via FROM sessions WHERE token_hash = $1",
		session.NewToken(cookieValue).Hash().String()).Scan(&got)
	if err != nil {
		t.Fatalf("query session issued_via: %v", err)
	}
	if session.IssuedVia(got) != session.IssuedViaSSO {
		t.Errorf("sessions.issued_via = %q, want %q", got, session.IssuedViaSSO)
	}
}

func sessionCookieValue(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			return c.Value
		}
	}
	t.Fatal("session cookie not set")
	return ""
}

func assertSessionExistsInDB(t *testing.T, cookieValue string) {
	t.Helper()
	if sessionRowCount(t, cookieValue) == 0 {
		t.Error("expected a session for the cookie value to exist in DB")
	}
	var plaintextRows int
	err := routeTestPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM sessions WHERE token_hash = $1", cookieValue).Scan(&plaintextRows)
	if err != nil {
		t.Fatalf("query session: %v", err)
	}
	if plaintextRows != 0 {
		t.Error("plaintext cookie value must not be stored in sessions.token_hash")
	}
}

func assertSessionNotExistsInDB(t *testing.T, cookieValue string) {
	t.Helper()
	if sessionRowCount(t, cookieValue) != 0 {
		t.Error("expected the session to be deleted from DB, but it still exists")
	}
}

func postJSON(t *testing.T, path string, body any) *http.Request {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func signupAndGetCookie(t *testing.T, router *chi.Mux, email string) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, signupRequest(t, email))
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup failed: %d %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			return c
		}
	}
	t.Fatal("no session cookie in signup response")
	return nil
}

// insertRouteTestLinkRequest stores a link request for userID, issued at
// issuedAt, and returns its plaintext token. email is only the address stored
// for the link page to show; it is not used to find the user.
func insertRouteTestLinkRequest(t *testing.T, userID, email string, issuedAt time.Time) ssolinkrequest.Token {
	t.Helper()
	req, token, err := ssolinkrequest.Issue(ssolinkrequest.IssueParams{
		UserID:   uuid.MustParse(userID),
		Provider: "mock",
		Subject:  "sub-" + userID,
		Email:    user.Email(email),
	}, issuedAt)
	if err != nil {
		t.Fatalf("issue link request: %v", err)
	}
	repo := repository.NewSSOLinkRequestRepository(routeTestPool, testTracerProvider)
	if err := db.NewPgxTxManager(routeTestPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return repo.ReplaceForUser(ctx, req)
	}); err != nil {
		t.Fatalf("store link request: %v", err)
	}
	return token
}

func linkRequestCount(t *testing.T, token ssolinkrequest.Token) int {
	t.Helper()
	var count int
	err := routeTestPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM sso_link_requests WHERE token_hash = $1", token.Hash().String(),
	).Scan(&count)
	if err != nil {
		t.Fatalf("count link requests: %v", err)
	}
	return count
}

func ssoLinkRouteRequest(t *testing.T, method string, token *ssolinkrequest.Token) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, ssoLinkPath, nil)
	if token != nil {
		req.AddCookie(&http.Cookie{Name: ssoLinkCookieName, Value: token.String()})
	}
	return req
}

func responseCode(t *testing.T, router *chi.Mux, req *http.Request) int {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec.Code
}

type loginResult struct {
	code int
	body string
}

func postLogin(t *testing.T, router *chi.Mux, email, password string) loginResult {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, postJSON(t, "/auth/login", map[string]string{
		fieldEmail: email, fieldPassword: password,
	}))
	return loginResult{code: rec.Code, body: rec.Body.String()}
}

type lockState struct {
	failedCount int
	lockedUntil *time.Time
}

func userLockState(t *testing.T, email string) lockState {
	t.Helper()
	var s lockState
	err := routeTestPool.QueryRow(context.Background(),
		"SELECT failed_login_count, locked_until FROM users WHERE email = $1", email).
		Scan(&s.failedCount, &s.lockedUntil)
	if err != nil {
		t.Fatalf("query user lock state: %v", err)
	}
	return s
}

func sessionCountFor(t *testing.T, email string) int {
	t.Helper()
	var n int
	err := routeTestPool.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM sessions s JOIN users u ON u.id = s.user_id WHERE u.email = $1`, email).Scan(&n)
	if err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	return n
}

const routeTestResetURLPrefix = routeTestWebAppOrigin + "/password-reset#token="

type resetRequestResult struct {
	code int
	body string
}

func postResetRequest(t *testing.T, router *chi.Mux, email string) resetRequestResult {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, postJSON(t, "/auth/password-reset/requests", map[string]string{
		fieldEmail: email,
	}))
	return resetRequestResult{code: rec.Code, body: rec.Body.String()}
}

// requestResetToken signs up email, requests a reset and returns the
// plaintext token from the queued email.
func requestResetToken(t *testing.T, router *chi.Mux, email string) string {
	t.Helper()
	if res := postResetRequest(t, router, email); res.code != http.StatusAccepted {
		t.Fatalf("reset request: %d %s", res.code, res.body)
	}
	urls := resetEmailURLs(t, email)
	if len(urls) == 0 {
		t.Fatal("no password_reset email queued")
	}
	plain, ok := strings.CutPrefix(urls[len(urls)-1], routeTestResetURLPrefix)
	if !ok || plain == "" {
		t.Fatalf("resetUrl = %q, want a token after %q", urls[len(urls)-1], routeTestResetURLPrefix)
	}
	return plain
}

func storedResetTokenHashes(t *testing.T, email string) []string {
	t.Helper()
	return queryStrings(t, `
		SELECT p.token_hash FROM password_reset_tokens p JOIN users u ON u.id = p.user_id
		WHERE u.email = $1`, email)
}

func resetEmailURLs(t *testing.T, email string) []string {
	t.Helper()
	return queryStrings(t, `
		SELECT n.template_params->>'resetUrl'
		FROM email_notifications n JOIN users u ON u.id = n.user_id
		WHERE u.email = $1 AND n.kind = 'password_reset' AND n.status = 'pending'
		ORDER BY n.requested_at, n.id`, email)
}

func queryStrings(t *testing.T, sql string, args ...any) []string {
	t.Helper()
	rows, err := routeTestPool.Query(context.Background(), sql, args...)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read rows: %v", err)
	}
	return out
}

func buildEventTestRouter() *chi.Mux {
	logger := slog.New(slog.DiscardHandler)
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	eventQueryRepo := repository.NewEventQueryRepository(routeTestPool, logger, testTracerProvider)
	eventRepo := repository.NewEventRepository(routeTestPool, logger, testTracerProvider)
	tagRepo := repository.NewTagRepository(routeTestPool, logger, testTracerProvider)
	seriesRepo := repository.NewRecurringEventSeriesRepository(routeTestPool, logger, testTracerProvider)
	txMgr := db.NewPgxTxManager(routeTestPool)

	signup := authuc.NewSignupCommand(userRepo, sessRepo, txMgr, usecase.RealClock{})
	login := newRouteTestLoginCommand(userRepo, sessRepo, txMgr)
	logout := authuc.NewLogoutCommand(sessRepo, txMgr)
	listEvents := eventuc.NewListEventsQuery(eventQueryRepo)
	createEvent := eventuc.NewCreateEventCommand(eventRepo, seriesRepo, tagRepo, txMgr)
	target := occurrencetarget.NewLocker(ownedevent.NewFinder(eventRepo, logger), seriesRepo)
	exclusion := seriesexclusion.NewDecider(seriesRepo)
	updateEvent := eventuc.NewUpdateEventCommand(eventRepo, seriesRepo, tagRepo, target, exclusion, txMgr)
	deleteEvent := eventuc.NewDeleteEventCommand(eventRepo, seriesRepo, target, exclusion, txMgr)
	searchEvents := eventuc.NewSearchEventsQuery(eventQueryRepo)

	auth := handler.NewAuthHandler(signup, login, logout, testMeterProvider, logger)
	ev := handler.NewEventHandler(listEvents, createEvent, updateEvent, deleteEvent, logger)
	evSearch := handler.NewEventSearchHandler(searchEvents, logger)

	r := chi.NewRouter()
	r.Post("/auth/signup", auth.Signup)
	r.Post("/auth/login", auth.Login)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/auth/me", auth.GetMe)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/events", ev.ServeHTTP)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/events/search", evSearch.SearchEvents)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/events", ev.CreateEvent)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Put("/events/{id}", ev.UpdateEvent)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/events/{id}", ev.DeleteEvent)
	return r
}

func insertRouteTestEvent(t *testing.T, userID, title string, start, end time.Time) string {
	t.Helper()
	var id string
	err := routeTestPool.QueryRow(context.Background(),
		"INSERT INTO events (user_id, title, start_at, end_at) VALUES ($1, $2, $3, $4) RETURNING id",
		userID, title, start, end,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}
	return id
}

func eventsRangePath(startAt, endAt time.Time) string {
	return fmt.Sprintf("/events?startAt=%s&endAt=%s",
		startAt.UTC().Format(time.RFC3339), endAt.UTC().Format(time.RFC3339))
}

func getUserIDFromCookie(t *testing.T, router *chi.Mux, cookie *http.Cookie) string {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/me", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /auth/me: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode me response: %v", err)
	}
	return body.ID
}

type routeTestEventWithSeries struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	StartAt         time.Time       `json:"startAt"`
	RecurringSeries json.RawMessage `json:"recurringSeries"`
}

// postDailyCount3Series creates a daily/count=3 series starting at start and
// returns the created first occurrence.
func postDailyCount3Series(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, start time.Time,
) routeTestEventWithSeries {
	t.Helper()
	body := fmt.Sprintf(`{
		"title": "Daily series",
		"startAt": "%s",
		"endAt":   "%s",
		"recurrence": {
			"pattern":  {"type": "daily"},
			"end":      {"type": "count", "count": 3},
			"timezone": "Asia/Tokyo"
		}
	}`, start.Format(time.RFC3339), start.Add(time.Hour).Format(time.RFC3339))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/events", strings.NewReader(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /events expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created routeTestEventWithSeries
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	return created
}

func getEventsWithSeries(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, start, end time.Time,
) []routeTestEventWithSeries {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, eventsRangePath(start, end), nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /events expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Events []routeTestEventWithSeries `json:"events"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	return body.Events
}

// putEventWithSeries sends PUT /events/{id} with times around start plus the
// extra JSON members, and returns the recorder.
func putEventWithSeries(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, id string, start time.Time, extra string,
) *httptest.ResponseRecorder {
	t.Helper()
	body := fmt.Sprintf(`{"title": "Edited", "startAt": "%s", "endAt": "%s"%s}`,
		start.Format(time.RFC3339), start.Add(time.Hour).Format(time.RFC3339), extra)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/events/"+id, strings.NewReader(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func decodeEventWithSeries(t *testing.T, rec *httptest.ResponseRecorder) routeTestEventWithSeries {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /events/{id} expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var ev routeTestEventWithSeries
	if err := json.NewDecoder(rec.Body).Decode(&ev); err != nil {
		t.Fatalf("decode PUT response: %v", err)
	}
	return ev
}

func countRouteTestSeries(t *testing.T) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM recurring_event_series").Scan(&n); err != nil {
		t.Fatalf("count series: %v", err)
	}
	return n
}

type routeTestSeries struct {
	ID  string `json:"id"`
	End struct {
		Type  string `json:"type"`
		Count *int   `json:"count"`
	} `json:"end"`
}

func decodeSeries(t *testing.T, raw json.RawMessage) routeTestSeries {
	t.Helper()
	var s routeTestSeries
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("decode recurringSeries %s: %v", raw, err)
	}
	return s
}

// postDailyCount5Series creates a daily/count=5 series and returns its
// occurrences in order of start.
func postDailyCount5Series(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, start time.Time,
) []routeTestEventWithSeries {
	t.Helper()
	body := fmt.Sprintf(`{
		"title": "Daily series",
		"startAt": "%s",
		"endAt":   "%s",
		"recurrence": {
			"pattern":  {"type": "daily"},
			"end":      {"type": "count", "count": 5},
			"timezone": "Asia/Tokyo"
		}
	}`, start.Format(time.RFC3339), start.Add(time.Hour).Format(time.RFC3339))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/events", strings.NewReader(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /events expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	occs := getEventsWithSeries(t, router, cookie, start.Add(-time.Hour), start.AddDate(0, 0, 5))
	if len(occs) != 5 {
		t.Fatalf("expected 5 occurrences, got %d", len(occs))
	}
	return occs
}

type eventSubscriptionTestDeps struct {
	router         *chi.Mux
	eventShareRepo domaineventshare.Repository
}

func buildEventSubscriptionTestRouter() eventSubscriptionTestDeps {
	logger := slog.New(slog.DiscardHandler)
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	eventQueryRepo := repository.NewEventQueryRepository(routeTestPool, logger, testTracerProvider)
	eventShareRepo := repository.NewEventShareRepository(routeTestPool, testTracerProvider)
	subsRepo := repository.NewEventSubscriptionRepository(routeTestPool, testTracerProvider)
	txMgr := db.NewPgxTxManager(routeTestPool)

	signup := authuc.NewSignupCommand(userRepo, sessRepo, txMgr, usecase.RealClock{})
	subscribeToShare := eventsubscriptionuc.NewSubscribeToShareCommand(
		validshare.NewFinder(eventShareRepo), eventQueryRepo, subsRepo, txMgr,
	)
	deleteSubscription := eventsubscriptionuc.NewDeleteSubscriptionCommand(subsRepo, txMgr, logger)

	auth := handler.NewAuthHandler(
		signup, newRouteTestLoginCommand(userRepo, sessRepo, txMgr), authuc.NewLogoutCommand(sessRepo, txMgr),
		testMeterProvider, logger,
	)
	sub := handler.NewEventSubscriptionHandler(subscribeToShare, deleteSubscription, logger)

	r := chi.NewRouter()
	r.Post("/auth/signup", auth.Signup)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/auth/me", auth.GetMe)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/shares/{token}/subscriptions", sub.SubscribeToShare)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/subscriptions/{id}", sub.DeleteSubscription)
	return eventSubscriptionTestDeps{router: r, eventShareRepo: eventShareRepo}
}

// insertRouteTestShare creates an event share directly through the
// repository (bypassing CreateShareCommand's future-only validation) so
// tests can set up an already-expired share.
func insertRouteTestShare(
	t *testing.T, repo domaineventshare.Repository, eventID uuid.UUID, expiresAt time.Time,
) string {
	t.Helper()
	token, err := domaineventshare.GenerateToken()
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	share, err := domaineventshare.New(uuid.New(), eventID, token.Hash(), expiresAt)
	if err != nil {
		t.Fatalf("build event share: %v", err)
	}
	if err := db.NewPgxTxManager(routeTestPool).RunInTx(context.Background(), func(ctx context.Context) error {
		_, err := repo.Create(ctx, share)
		return err
	}); err != nil {
		t.Fatalf("insert event share: %v", err)
	}
	return token.String()
}

func subscribeReq(t *testing.T, token string, cookie *http.Cookie) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/shares/"+token+"/subscriptions", nil)
	req.AddCookie(cookie)
	return req
}

func assertEventSubscriptionCountInDB(t *testing.T, eventID, userID string) int {
	t.Helper()
	var count int
	err := routeTestPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM event_subscriptions WHERE event_id = $1 AND user_id = $2", eventID, userID,
	).Scan(&count)
	if err != nil {
		t.Fatalf("query event_subscriptions: %v", err)
	}
	return count
}

func buildTagTestRouter() *chi.Mux {
	logger := slog.New(slog.DiscardHandler)
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	tagRepo := repository.NewTagRepository(routeTestPool, logger, testTracerProvider)
	txMgr := db.NewPgxTxManager(routeTestPool)

	signup := authuc.NewSignupCommand(userRepo, sessRepo, txMgr, usecase.RealClock{})
	login := newRouteTestLoginCommand(userRepo, sessRepo, txMgr)
	logout := authuc.NewLogoutCommand(sessRepo, txMgr)

	auth := handler.NewAuthHandler(signup, login, logout, testMeterProvider, logger)
	tg := handler.NewTagHandler(
		taguc.NewListTagsQuery(repository.NewTagQueryRepository(routeTestPool, logger, testTracerProvider)),
		taguc.NewCreateTagCommand(tagRepo, txMgr),
		taguc.NewUpdateTagCommand(tagRepo, txMgr),
		taguc.NewDeleteTagCommand(tagRepo, txMgr),
		logger,
	)

	r := chi.NewRouter()
	r.Post("/auth/signup", auth.Signup)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/auth/me", auth.GetMe)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/tags", tg.ListTags)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/tags", tg.CreateTag)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Put("/tags/{id}", tg.UpdateTag)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/tags/{id}", tg.DeleteTag)
	return r
}

func insertRouteTestTag(t *testing.T, userID, name, color string, createdAt time.Time) string {
	t.Helper()
	var id string
	if err := routeTestPool.QueryRow(context.Background(),
		"INSERT INTO tags (user_id, name, color, created_at) VALUES ($1, $2, $3, $4) RETURNING id",
		userID, name, color, createdAt,
	).Scan(&id); err != nil {
		t.Fatalf("insert tag: %v", err)
	}
	return id
}

func insertRouteTestEventTag(t *testing.T, eventID, tagID string, position int) {
	t.Helper()
	if _, err := routeTestPool.Exec(context.Background(),
		"INSERT INTO event_tags (event_id, tag_id, position) VALUES ($1, $2, $3)",
		eventID, tagID, position,
	); err != nil {
		t.Fatalf("insert event tag: %v", err)
	}
}

func newRouteTestLinkIdentityCommand(
	userRepo user.Repository,
	sessRepo session.Repository,
	linkRepo ssolinkrequest.Repository,
	idRepo useridentity.Repository,
	txMgr usecase.TransactionManager,
) *ssouc.LinkIdentityCommand {
	keys, err := routeTestTwoFactorKeys()
	if err != nil {
		panic("parse two-factor master keys: " + err.Error())
	}
	templates, origin := newRouteTestEmailDeps()
	notifRepo := repository.NewEmailNotificationRepository(routeTestPool, testLogger, testTracerProvider)
	return ssouc.NewLinkIdentityCommand(
		linkRepo, userRepo, idRepo, sessRepo, notifRepo,
		repository.NewTwoFactorCredentialRepository(routeTestPool, testTracerProvider),
		txMgr, usecase.RealClock{}, twofactorcrypto.NewSecretCipher(keys), templates, origin,
	)
}

// setupSSORouteTest also names sso_authorizations, which setupRouteTest
// truncates only through the foreign key to users.
func setupSSORouteTest(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		if _, err := routeTestPool.Exec(context.Background(),
			"TRUNCATE TABLE sessions, users, sso_authorizations RESTART IDENTITY CASCADE",
		); err != nil {
			t.Errorf("truncate tables: %v", err)
		}
	})
}

func authorizationCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM sso_authorizations",
	).Scan(&n); err != nil {
		t.Fatalf("count authorizations: %v", err)
	}
	return n
}

const lockTestWrongPassword = "WrongPass1!"

func lockEmails(t *testing.T, email string) []string {
	t.Helper()
	rows, err := routeTestPool.Query(context.Background(), `
		SELECT n.template_params->>'resetRequestUrl'
		FROM email_notifications n JOIN users u ON u.id = n.user_id
		WHERE u.email = $1 AND n.kind = 'account_locked'`, email)
	if err != nil {
		t.Fatalf("query lock emails: %v", err)
	}
	defer rows.Close()
	var urls []string
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			t.Fatalf("scan lock email: %v", err)
		}
		urls = append(urls, url)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read lock emails: %v", err)
	}
	return urls
}

func execRouteTestSQL(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := routeTestPool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

// insertRouteTestEmailChangeRequest stores an unused, unexpired email change
// link for the user registered with email.
func insertRouteTestEmailChangeRequest(t *testing.T, email string) {
	t.Helper()
	execRouteTestSQL(t, `
		INSERT INTO email_change_requests (user_id, token_hash, new_email, expires_at)
		SELECT id, gen_random_uuid()::text, 'new-' || email, NOW() + INTERVAL '24 hours'
		FROM users WHERE email = $1`, email)
}

func emailChangeRequestCount(t *testing.T, email string) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM email_change_requests r JOIN users u ON u.id = r.user_id
		WHERE u.email = $1`, email).Scan(&n); err != nil {
		t.Fatalf("count email change requests: %v", err)
	}
	return n
}

func sessionReauthenticatedAt(t *testing.T, cookie *http.Cookie) *time.Time {
	t.Helper()
	var at *time.Time
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT reauthenticated_at FROM sessions WHERE token_hash = $1",
		session.NewToken(cookie.Value).Hash().String()).Scan(&at); err != nil {
		t.Fatalf("query reauthenticated_at: %v", err)
	}
	return at
}

type passwordRouteResult struct {
	code int
	body string
}

func postPasswordRoute(
	t *testing.T, router *chi.Mux, path string, cookie *http.Cookie, body map[string]string,
) passwordRouteResult {
	t.Helper()
	req := postJSON(t, path, body)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return passwordRouteResult{code: rec.Code, body: strings.TrimSpace(rec.Body.String())}
}

// loginAndGetCookie signs in an existing user, creating another session.
func loginAndGetCookie(t *testing.T, router *chi.Mux, email string) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, loginRequest(t, email))
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			return c
		}
	}
	t.Fatalf("no session cookie in login response: %d %s", rec.Code, rec.Body.String())
	return nil
}

// memoryLimiter is a sliding-window ratelimit.Limiter kept in memory; the
// Redis implementation has its own integration test.
type memoryLimiter struct {
	mu     sync.Mutex
	events map[string][]time.Time
}

func (l *memoryLimiter) Check(
	_ context.Context, p ratelimit.Policy, key string, now time.Time,
) (ratelimit.Decision, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := p.Name + ":" + key
	kept := l.events[k][:0]
	for _, e := range l.events[k] {
		if e.After(now.Add(-p.Window)) {
			kept = append(kept, e)
		}
	}
	l.events[k] = kept
	if len(kept) < p.Limit {
		return ratelimit.Decision{Allowed: true}, nil
	}
	return ratelimit.Decision{RetryAfter: kept[0].Add(p.Window).Sub(now)}, nil
}

func (l *memoryLimiter) Record(_ context.Context, p ratelimit.Policy, key string, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := p.Name + ":" + key
	l.events[k] = append(l.events[k], now)
	return nil
}

func newMemoryLimiter() *memoryLimiter {
	return &memoryLimiter{events: map[string][]time.Time{}}
}

func insertRouteTestEventSubscription(t *testing.T, eventID, userID string) string {
	t.Helper()
	var id string
	err := routeTestPool.QueryRow(context.Background(),
		"INSERT INTO event_subscriptions (event_id, user_id) VALUES ($1, $2) RETURNING id",
		eventID, userID,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert event subscription: %v", err)
	}
	return id
}

// signupReauthenticated signs up a user whose session was reauthenticated a
// minute ago.
func signupReauthenticated(t *testing.T, router *chi.Mux, email string) *http.Cookie {
	t.Helper()
	cookie := signupAndGetCookie(t, router, email)
	execRouteTestSQL(t, `UPDATE sessions SET reauthenticated_at = NOW() - INTERVAL '1 minute'
		WHERE user_id = (SELECT id FROM users WHERE email = $1)`, email)
	return cookie
}

const (
	caseNeverReauthenticated  = "never reauthenticated"
	sqlClearReauthentication  = "UPDATE sessions SET reauthenticated_at = NULL"
	sqlExpireReauthentication = "UPDATE sessions SET reauthenticated_at = NOW() - INTERVAL '10 minutes'"
)

// seedRouteTestTwoFactor stores, for the user registered with email, enabled
// two-factor settings with two recovery codes and two unexpired challenges,
// as if they had passed the first login step on two devices.
func seedRouteTestTwoFactor(t *testing.T, email string) {
	t.Helper()
	execRouteTestSQL(t, `
		INSERT INTO user_totp_credentials (user_id, encrypted_secret, key_version, enabled_at)
		SELECT id, '\x00'::bytea, 1, NOW() FROM users WHERE email = $1`, email)
	execRouteTestSQL(t, `
		INSERT INTO user_recovery_codes (user_id, code_hash, key_version)
		SELECT id, gen_random_uuid()::text, 1 FROM users, generate_series(1, 2) WHERE email = $1`, email)
	execRouteTestSQL(t, `
		INSERT INTO two_factor_challenges (token_hash, user_id, expires_at)
		SELECT gen_random_uuid()::text, id, NOW() + INTERVAL '5 minutes'
		FROM users, generate_series(1, 2) WHERE email = $1`, email)
}

type twoFactorRows struct {
	challenges, credentials, recoveryCodes, registrations int
}

func twoFactorRowCounts(t *testing.T, email string) twoFactorRows {
	t.Helper()
	var got twoFactorRows
	if err := routeTestPool.QueryRow(context.Background(), `
		SELECT
			(SELECT COUNT(*) FROM two_factor_challenges c WHERE c.user_id = u.id),
			(SELECT COUNT(*) FROM user_totp_credentials c WHERE c.user_id = u.id),
			(SELECT COUNT(*) FROM user_recovery_codes c WHERE c.user_id = u.id),
			(SELECT COUNT(*) FROM totp_registrations c WHERE c.user_id = u.id)
		FROM users u WHERE u.email = $1`, email,
	).Scan(&got.challenges, &got.credentials, &got.recoveryCodes, &got.registrations); err != nil {
		t.Fatalf("count two-factor rows: %v", err)
	}
	return got
}

// assertTwoFactorChallengesDeleted checks that only the challenges of email
// were deleted, keeping its settings and the other user's challenges
// (SPEC-016).
func assertTwoFactorChallengesDeleted(t *testing.T, email, otherEmail string) {
	t.Helper()
	want := twoFactorRows{challenges: 0, credentials: 1, recoveryCodes: 2}
	if got := twoFactorRowCounts(t, email); got != want {
		t.Errorf("two-factor rows = %+v, want %+v", got, want)
	}
	wantOther := twoFactorRows{challenges: 2, credentials: 1, recoveryCodes: 2}
	if got := twoFactorRowCounts(t, otherEmail); got != wantOther {
		t.Errorf("other user's two-factor rows = %+v, want %+v unchanged", got, wantOther)
	}
}

// buildFreeBusyLinksTestRouter serves the free/busy link issuer endpoints
// with real repositories.
func buildFreeBusyLinksTestRouter() *chi.Mux {
	logger := slog.New(slog.DiscardHandler)
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	txMgr := db.NewPgxTxManager(routeTestPool)

	signup := authuc.NewSignupCommand(userRepo, sessRepo, txMgr, usecase.RealClock{})
	auth := handler.NewAuthHandler(signup, newRouteTestLoginCommand(userRepo, sessRepo, txMgr),
		authuc.NewLogoutCommand(sessRepo, txMgr), testMeterProvider, logger)
	fblRepo := repository.NewFreeBusyLinkRepository(routeTestPool, testTracerProvider)
	fbl := handler.NewFreeBusyLinkHandler(
		freebusylinkuc.NewListLinksQuery(
			repository.NewFreeBusyLinkQueryRepository(routeTestPool, testTracerProvider), usecase.RealClock{},
		),
		freebusylinkuc.NewDeleteLinkCommand(fblRepo, txMgr),
		freebusylinkuc.NewIssueLinkCommand(fblRepo, txMgr, usecase.RealClock{}),
		logger,
	)

	r := chi.NewRouter()
	r.Use(mw.LimitRequestBody(mw.MaxRequestBodyBytes))
	r.Post("/auth/signup", auth.Signup)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/auth/me", auth.GetMe)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/free-busy-links", fbl.ListFreeBusyLinks)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/free-busy-links", fbl.IssueFreeBusyLink)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/free-busy-links/{id}", fbl.DeleteFreeBusyLink)
	return r
}

func getFreeBusyLinks(t *testing.T, router *chi.Mux, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/free-busy-links", nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func insertFreeBusyLinksTestLink(
	t *testing.T, userID, tokenHash, note string, expiresAt, createdAt time.Time,
) string {
	t.Helper()
	var id string
	err := routeTestPool.QueryRow(t.Context(),
		`INSERT INTO free_busy_links (
		    user_id, token_hash, recipient_note, start_date, end_date,
		    weekday_mask, start_minute, end_minute, timezone, expires_at, created_at
		)
		VALUES ($1, $2, $3, '2027-01-04', '2027-02-28', 21, 540, 1080, 'Asia/Tokyo', $4, $5)
		RETURNING id`,
		userID, tokenHash, note, expiresAt, createdAt,
	).Scan(&id)
	if err != nil {
		t.Fatalf("insert free_busy_links: %v", err)
	}
	return id
}

// currentTOTPCode returns the current 6-digit TOTP code for the given secret,
// using the same defaults (SHA-1, 30 s, 6 digits) as the domain validator.
func currentTOTPCode(t *testing.T, secret totp.Secret) string {
	t.Helper()
	// pqtotp.GenerateCode uses SHA-1, 30 s period, 6 digits — the same defaults
	// as totp.validateOpts so a code generated here is accepted by VerifyCode.
	code, err := pqtotp.GenerateCode(secret.Base32(), time.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	return code
}

// enabledTwoFactor holds a user's ID and the second factors (TOTP secret,
// recovery codes) the user holds after enabling two-factor authentication
// through the repository.
type enabledTwoFactor struct {
	userID string
	secret totp.Secret
	codes  []twofactorcredential.PlainRecoveryCode
}

func enableRouteTestTwoFactor(t *testing.T, userID string) enabledTwoFactor {
	t.Helper()
	keys, err := routeTestTwoFactorKeys()
	if err != nil {
		t.Fatalf("parse master keys: %v", err)
	}
	id := uuid.MustParse(userID)
	secret, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret: %v", err)
	}
	enc, version, err := twofactorcrypto.NewSecretCipher(keys).Encrypt(id, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	cred, codes, err := twofactorcredential.Enable(twofactorcredential.EnableParams{
		UserID: id, EncryptedSecret: enc, KeyVersion: version, Now: time.Now(),
	}, twofactorcrypto.NewRecoveryCodeHasher(keys))
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	repo := repository.NewTwoFactorCredentialRepository(routeTestPool, testTracerProvider)
	if err := db.NewPgxTxManager(routeTestPool).RunInTx(t.Context(), func(ctx context.Context) error {
		return repo.Create(ctx, cred)
	}); err != nil {
		t.Fatalf("create credential: %v", err)
	}
	return enabledTwoFactor{userID: userID, secret: secret, codes: codes}
}

func (e enabledTwoFactor) currentCode(t *testing.T) string {
	t.Helper()
	code, err := pqtotp.GenerateCodeCustom(e.secret.Base32(), time.Now(), pqtotp.ValidateOpts{
		Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom: %v", err)
	}
	return code
}

// twoFactorLinkWrongCode is a fixed wrong authenticator code; tests that send
// it call skipIfWrongCodeAccepted first.
const twoFactorLinkWrongCode = "000000"

type startRegistrationRouteResult struct {
	code       int
	body       string
	secret     string
	otpauthURI string
}

func postStartRegistrationRoute(t *testing.T, router *chi.Mux, cookie *http.Cookie) startRegistrationRouteResult {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, startRegistrationPath, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	res := startRegistrationRouteResult{code: rec.Code, body: strings.TrimSpace(rec.Body.String())}
	if rec.Code == http.StatusOK {
		var body struct {
			Secret     string `json:"secret"`
			OtpauthURI string `json:"otpauthUri"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode body %q: %v", res.body, err)
		}
		res.secret, res.otpauthURI = body.Secret, body.OtpauthURI
	}
	return res
}

func countRouteTestRows(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

// skipIfWrongCodeAccepted skips when the random secret happens to accept the
// wrong code, as the steps before and after the current one are accepted too.
func skipIfWrongCodeAccepted(t *testing.T, e enabledTwoFactor) {
	t.Helper()
	now := time.Now()
	for _, d := range []time.Duration{-totp.PeriodSeconds * time.Second, 0, totp.PeriodSeconds * time.Second} {
		code, err := pqtotp.GenerateCodeCustom(e.secret.Base32(), now.Add(d), pqtotp.ValidateOpts{
			Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
		})
		if err != nil {
			t.Fatalf("GenerateCodeCustom: %v", err)
		}
		if code == twoFactorLinkWrongCode {
			t.Skip("the secret accepts the wrong code")
		}
	}
}

func lastUsedTimeStep(t *testing.T, email string) int64 {
	t.Helper()
	var step int64
	if err := routeTestPool.QueryRow(context.Background(), `
		SELECT c.last_used_time_step FROM user_totp_credentials c JOIN users u ON u.id = c.user_id
		WHERE u.email = $1`, email).Scan(&step); err != nil {
		t.Fatalf("query last_used_time_step: %v", err)
	}
	return step
}
