package sso_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	ssoauthorizationmock "github.com/Haya372/ai-trial/backend/domain/ssoauthorization/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
	ratelimitmock "github.com/Haya372/ai-trial/backend/usecase/ratelimit/generated"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
	ssomock "github.com/Haya372/ai-trial/backend/usecase/sso/generated"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

const authzURL = "https://idp.example.com/authorize?client_id=x"

var (
	authzNow      = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	authzIP       = netip.MustParseAddr("192.0.2.10")
	errAuthzDB    = errors.New("db failure")
	errAuthzRedis = errors.New("redis down")
	errAuthzIdP   = errors.New("discovery failed")
)

type authzDeps struct {
	idp     *ssomock.MockIdentityProvider
	repo    *ssoauthorizationmock.MockRepository
	limiter *ratelimitmock.MockLimiter
	logs    *bytes.Buffer
	cmd     *sso.CreateAuthorizationCommand
}

func newAuthzDeps(t *testing.T) authzDeps {
	t.Helper()
	ctrl := gomock.NewController(t)
	idp := ssomock.NewMockIdentityProvider(ctrl)
	repo := ssoauthorizationmock.NewMockRepository(ctrl)
	limiter := ratelimitmock.NewMockLimiter(ctrl)
	registry := sso.NewIdentityProviderRegistry(map[string]sso.IdentityProvider{testProvider: idp})
	logs := &bytes.Buffer{}
	cmd := sso.NewCreateAuthorizationCommand(
		registry, repo, &testutil.MarkingTxManager{}, limiter, testutil.FixedClock{Time: authzNow},
		slog.New(slog.NewJSONHandler(logs, nil)),
	)
	return authzDeps{idp: idp, repo: repo, limiter: limiter, logs: logs, cmd: cmd}
}

func authzInput() sso.CreateAuthorizationInput {
	return sso.CreateAuthorizationInput{Provider: testProvider, ClientIP: authzIP}
}

func (d authzDeps) allowCheck() {
	d.limiter.EXPECT().Check(gomock.Any(), sso.AuthorizationPolicy, "192.0.2.10", authzNow).
		Return(ratelimit.Decision{Allowed: true}, nil)
}

func TestCreateAuthorizationCommand_Execute_Success_SavesAndRecords(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()

	var gotState ssoauthorization.State
	var gotNonce, gotVerifier string
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			ctx context.Context, s ssoauthorization.State, nonce, cv string, opts sso.AuthorizationURLOptions,
		) (string, error) {
			if opts.RequireFreshLogin {
				t.Error("a login request must not require a fresh login")
			}
			if _, ok := ctx.Deadline(); !ok {
				t.Error("BuildAuthorizationURL ctx has no deadline")
			}
			gotState, gotNonce, gotVerifier = s, nonce, cv
			return authzURL, nil
		})
	var saved ssoauthorization.SSOAuthorization
	d.repo.EXPECT().Create(testutil.InTx{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, a ssoauthorization.SSOAuthorization) error {
			saved = a
			return nil
		})
	d.limiter.EXPECT().Record(gomock.Any(), sso.AuthorizationPolicy, "192.0.2.10", authzNow).Return(nil)

	out, err := d.cmd.Execute(context.Background(), authzInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.AuthorizationURL != authzURL {
		t.Errorf("AuthorizationURL = %q, want %q", out.AuthorizationURL, authzURL)
	}
	if out.State.String() == "" || out.State != gotState {
		t.Errorf("returned state differs from the one sent to the IdP")
	}
	if saved == nil {
		t.Fatal("authorization not saved")
	}
	if saved.StateHash() != out.State.Hash() {
		t.Error("saved StateHash is not the hash of the returned state")
	}
	if saved.Purpose() != ssoauthorization.PurposeLogin {
		t.Errorf("Purpose = %q, want login", saved.Purpose())
	}
	if saved.Provider() != testProvider {
		t.Errorf("Provider = %q, want mock", saved.Provider())
	}
	if saved.Nonce() != gotNonce || saved.CodeVerifier() != gotVerifier {
		t.Error("saved nonce/code_verifier differ from the ones sent to the IdP")
	}
	if !saved.ExpiresAt().Equal(authzNow.Add(ssoauthorization.ExpiryDuration)) {
		t.Errorf("ExpiresAt = %v, want now+10m", saved.ExpiresAt())
	}
}

func TestCreateAuthorizationCommand_Execute_IPv6_UsesSlash64Key(t *testing.T) {
	d := newAuthzDeps(t)
	d.limiter.EXPECT().Check(gomock.Any(), sso.AuthorizationPolicy, "2001:db8:1:2::/64", authzNow).
		Return(ratelimit.Decision{Allowed: true}, nil)
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(authzURL, nil)
	d.repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)
	d.limiter.EXPECT().Record(gomock.Any(), sso.AuthorizationPolicy, "2001:db8:1:2::/64", authzNow).Return(nil)

	in := authzInput()
	in.ClientIP = netip.MustParseAddr("2001:db8:1:2:3:4:5:6")
	if _, err := d.cmd.Execute(context.Background(), in); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCreateAuthorizationCommand_Execute_UnknownProvider_ReturnsErrorWithoutCheck(t *testing.T) {
	d := newAuthzDeps(t)

	in := authzInput()
	in.Provider = "google"
	_, err := d.cmd.Execute(context.Background(), in)
	if !errors.Is(err, sso.ErrUnknownIdentityProvider) {
		t.Errorf("expected ErrUnknownIdentityProvider, got %v", err)
	}
}

func TestCreateAuthorizationCommand_Execute_LimitReached_ReturnsLimitExceeded(t *testing.T) {
	d := newAuthzDeps(t)
	d.limiter.EXPECT().Check(gomock.Any(), sso.AuthorizationPolicy, "192.0.2.10", authzNow).
		Return(ratelimit.Decision{Allowed: false, RetryAfter: 90 * time.Second}, nil)

	_, err := d.cmd.Execute(context.Background(), authzInput())
	var le *ratelimit.LimitExceededError
	if !errors.As(err, &le) {
		t.Fatalf("expected *ratelimit.LimitExceededError, got %v", err)
	}
	if le.RetryAfter != 90*time.Second {
		t.Errorf("RetryAfter = %v, want 90s", le.RetryAfter)
	}
}

func TestCreateAuthorizationCommand_Execute_CheckFails_ReturnsError(t *testing.T) {
	d := newAuthzDeps(t)
	d.limiter.EXPECT().Check(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(ratelimit.Decision{}, errAuthzRedis)

	_, err := d.cmd.Execute(context.Background(), authzInput())
	if !errors.Is(err, errAuthzRedis) {
		t.Errorf("expected redis error, got %v", err)
	}
}

func TestCreateAuthorizationCommand_Execute_IdPFails_ReturnsFailedWithoutSaving(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return("", errAuthzIdP)

	_, err := d.cmd.Execute(context.Background(), authzInput())
	if !errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("expected ErrIdentityProviderFailed, got %v", err)
	}
}

func TestCreateAuthorizationCommand_Execute_CreateFails_ReturnsErrorWithoutRecording(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(authzURL, nil)
	d.repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(errAuthzDB)

	_, err := d.cmd.Execute(context.Background(), authzInput())
	if !errors.Is(err, errAuthzDB) {
		t.Errorf("expected db error, got %v", err)
	}
}

func TestCreateAuthorizationCommand_Execute_RecordFails_StillSucceeds(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(authzURL, nil)
	d.repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)
	d.limiter.EXPECT().Record(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(errAuthzRedis)

	out, err := d.cmd.Execute(context.Background(), authzInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.AuthorizationURL != authzURL {
		t.Errorf("AuthorizationURL = %q, want %q", out.AuthorizationURL, authzURL)
	}
}

// The row is already saved when Record runs, so a client that disconnects
// right then must not keep the request from being counted.
func TestCreateAuthorizationCommand_Execute_ClientGoneAfterSave_StillRecords(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(authzURL, nil)
	ctx, cancel := context.WithCancel(context.Background())
	d.repo.EXPECT().Create(gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, ssoauthorization.SSOAuthorization) error {
			cancel()
			return nil
		})
	d.limiter.EXPECT().Record(gomock.Any(), sso.AuthorizationPolicy, "192.0.2.10", authzNow).
		DoAndReturn(func(ctx context.Context, _ ratelimit.Policy, _ string, _ time.Time) error {
			if err := ctx.Err(); err != nil {
				t.Errorf("Record got a done context: %v", err)
			}
			return nil
		})

	if _, err := d.cmd.Execute(ctx, authzInput()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCreateAuthorizationCommand_Execute_IdPFails_LogsError(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return("", errAuthzIdP)

	if _, err := d.cmd.Execute(context.Background(), authzInput()); !errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Fatalf("expected ErrIdentityProviderFailed, got %v", err)
	}

	var entry map[string]any
	if err := json.Unmarshal(d.logs.Bytes(), &entry); err != nil {
		t.Fatalf("want one JSON log entry, got %q: %v", d.logs.String(), err)
	}
	if entry["level"] != "ERROR" || entry["provider"] != testProvider || entry["error"] != errAuthzIdP.Error() {
		t.Errorf("log = %v, want ERROR with provider %q and error %q", entry, testProvider, errAuthzIdP)
	}
}

// A client that disconnects while the row is being saved must not leave a
// row that is never counted.
func TestCreateAuthorizationCommand_Execute_ClientGoneBeforeSave_SavesAndRecords(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()
	ctx, cancel := context.WithCancel(context.Background())
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			context.Context, ssoauthorization.State, string, string, sso.AuthorizationURLOptions,
		) (string, error) {
			cancel()
			return authzURL, nil
		})
	d.repo.EXPECT().Create(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ ssoauthorization.SSOAuthorization) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("Create ctx has no deadline")
			}
			return ctx.Err()
		})
	d.limiter.EXPECT().Record(gomock.Any(), sso.AuthorizationPolicy, "192.0.2.10", authzNow).Return(nil)

	if _, err := d.cmd.Execute(ctx, authzInput()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// A slow save must not use up the time Record needs, or the saved row would
// go uncounted.
func TestCreateAuthorizationCommand_Execute_SlowSave_RecordGetsItsOwnBudget(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(authzURL, nil)
	var saveDeadline time.Time
	d.repo.EXPECT().Create(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ ssoauthorization.SSOAuthorization) error {
			saveDeadline, _ = ctx.Deadline()
			time.Sleep(20 * time.Millisecond)
			return nil
		})
	d.limiter.EXPECT().Record(gomock.Any(), sso.AuthorizationPolicy, "192.0.2.10", authzNow).
		DoAndReturn(func(ctx context.Context, _ ratelimit.Policy, _ string, _ time.Time) error {
			recordDeadline, ok := ctx.Deadline()
			if !ok || !recordDeadline.After(saveDeadline) {
				t.Errorf("Record deadline %v is not later than the save deadline %v", recordDeadline, saveDeadline)
			}
			return nil
		})

	if _, err := d.cmd.Execute(context.Background(), authzInput()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// --- reauth tests ---

// buildPasswordlessUser builds a user without a password for reauth tests.
func buildPasswordlessUser(t *testing.T) user.User {
	t.Helper()
	email, err := user.NewEmail("reauth@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	return user.NewWithoutPassword(uuid.New(), email, "Reauth User")
}

// buildUserWithPassword builds a user with a password for reauth tests.
func buildUserWithPassword(t *testing.T) user.User {
	t.Helper()
	email, err := user.NewEmail("pw@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	return user.New(uuid.New(), email, "PW User", user.NewPasswordFromHash("$2a$10$hash"))
}

// reauth input helpers.
func reauthInput(u user.User) sso.CreateAuthorizationInput {
	return sso.CreateAuthorizationInput{
		Provider: testProvider,
		ClientIP: authzIP,
		Purpose:  ssoauthorization.PurposeReauth,
		User:     u,
	}
}

func TestCreateAuthorizationCommand_Reauth_SuccessPasswordless_SavesWithPurposeAndRequireFreshLogin(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()

	u := buildPasswordlessUser(t)
	var gotOpts sso.AuthorizationURLOptions
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ ssoauthorization.State, _, _ string, opts sso.AuthorizationURLOptions,
		) (string, error) {
			gotOpts = opts
			return authzURL, nil
		})
	var saved ssoauthorization.SSOAuthorization
	d.repo.EXPECT().Create(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a ssoauthorization.SSOAuthorization) error {
			saved = a
			return nil
		})
	d.limiter.EXPECT().Record(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)

	out, err := d.cmd.Execute(context.Background(), reauthInput(u))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.AuthorizationURL != authzURL {
		t.Errorf("AuthorizationURL = %q, want %q", out.AuthorizationURL, authzURL)
	}
	if !gotOpts.RequireFreshLogin {
		t.Error("BuildAuthorizationURL must be called with RequireFreshLogin=true for reauth")
	}
	if saved == nil {
		t.Fatal("authorization not saved")
	}
	if saved.Purpose() != ssoauthorization.PurposeReauth {
		t.Errorf("Purpose = %q, want reauth", saved.Purpose())
	}
	uid, ok := saved.UserID()
	if !ok || uid != u.ID() {
		t.Errorf("UserID = %v, ok=%v, want %v", uid, ok, u.ID())
	}
}

func TestCreateAuthorizationCommand_Reauth_PasswordUser_ReturnsPasswordSet_WithoutSave(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()

	u := buildUserWithPassword(t)
	_, err := d.cmd.Execute(context.Background(), reauthInput(u))
	if !errors.Is(err, sso.ErrReauthPasswordSet) {
		t.Errorf("expected ErrReauthPasswordSet, got %v", err)
	}
}

func TestCreateAuthorizationCommand_Reauth_NoUser_ReturnsRequiresSession(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()

	in := sso.CreateAuthorizationInput{
		Provider: testProvider,
		ClientIP: authzIP,
		Purpose:  ssoauthorization.PurposeReauth,
		User:     nil,
	}
	_, err := d.cmd.Execute(context.Background(), in)
	if !errors.Is(err, sso.ErrReauthRequiresSession) {
		t.Errorf("expected ErrReauthRequiresSession, got %v", err)
	}
}

func TestCreateAuthorizationCommand_Reauth_RateLimitAppliesEqually(t *testing.T) {
	d := newAuthzDeps(t)
	// Same policy and IP key as login — purpose does not change the key.
	d.limiter.EXPECT().Check(gomock.Any(), sso.AuthorizationPolicy, "192.0.2.10", authzNow).
		Return(ratelimit.Decision{Allowed: false, RetryAfter: 30 * time.Second}, nil)

	u := buildPasswordlessUser(t)
	_, err := d.cmd.Execute(context.Background(), reauthInput(u))
	if _, ok := errors.AsType[*ratelimit.LimitExceededError](err); !ok {
		t.Errorf("expected LimitExceededError, got %v", err)
	}
}

func TestCreateAuthorizationCommand_Reauth_RequireFreshLoginOptSetToTrue(t *testing.T) {
	d := newAuthzDeps(t)
	d.allowCheck()

	u := buildPasswordlessUser(t)
	var capturedOpts sso.AuthorizationURLOptions
	d.idp.EXPECT().BuildAuthorizationURL(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ ssoauthorization.State, _, _ string, opts sso.AuthorizationURLOptions,
		) (string, error) {
			capturedOpts = opts
			return authzURL, nil
		})
	d.repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)
	d.limiter.EXPECT().Record(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)

	if _, err := d.cmd.Execute(context.Background(), reauthInput(u)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !capturedOpts.RequireFreshLogin {
		t.Error("RequireFreshLogin must be true for reauth")
	}
}
