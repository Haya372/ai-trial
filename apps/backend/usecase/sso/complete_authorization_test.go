package sso_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/session"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	ssoauthmock "github.com/Haya372/ai-trial/backend/domain/ssoauthorization/generated"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	ssolinkrequestmock "github.com/Haya372/ai-trial/backend/domain/ssolinkrequest/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	useridentitymock "github.com/Haya372/ai-trial/backend/domain/useridentity/generated"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
	ssomock "github.com/Haya372/ai-trial/backend/usecase/sso/generated"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

const (
	cbAliceName    = "Alice"
	cbAliceEmail   = "alice@example.com"
	cbInvalidEmail = "not-an-email"
	cbSubABC       = "sub-abc"
)

var (
	cbNow         = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	cbProvider    = "mock"
	cbCode        = "auth-code-123"
	cbCookieState = "cookie-state-abc"
	cbBodyState   = "cookie-state-abc" // matches cookie by default
	cbUserID      = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	errCBIdP      = errors.New("token endpoint error")
	errCBFail     = errors.New("fail")
)

// buildAuthorizationForCB returns a valid SSOAuthorization for cbProvider.
func buildAuthorizationForCB(t *testing.T) ssoauthorization.SSOAuthorization {
	t.Helper()
	a, _, err := ssoauthorization.Issue(cbProvider, strings.Repeat("a", 43), cbNow)
	if err != nil {
		t.Fatalf("issue authorization: %v", err)
	}
	return a
}

// buildUser returns a user with the given email and optional password hash.
func buildUser(t *testing.T, email string, hasPassword bool) user.User {
	t.Helper()
	var passwordHash string
	if hasPassword {
		passwordHash = "bcrypt-hash"
	}
	u, err := user.Restore(user.RestoreParams{
		ID:           cbUserID,
		Email:        user.Email(email),
		DisplayName:  "Test User",
		PasswordHash: passwordHash,
	})
	if err != nil {
		t.Fatalf("restore user: %v", err)
	}
	return u
}

// buildLinkedIdentity returns a UserIdentity for cbProvider linked to cbUserID.
func buildLinkedIdentity(t *testing.T) useridentity.UserIdentity {
	t.Helper()
	i, err := useridentity.New(cbUserID, cbProvider, cbSubABC, cbNow)
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	return i
}

// buildCmd constructs the CompleteAuthorizationCommand with mocks. It wires
// cbCookieState into the registry for the default provider and uses a stub tx.
func buildCmd(
	t *testing.T,
	userRepo user.Repository,
	identityRepo useridentity.Repository,
	sessionRepo session.Repository,
	linkRepo ssolinkrequest.Repository,
	authRepo ssoauthorization.Repository,
	idp sso.IdentityProvider,
) *sso.CompleteAuthorizationCommand {
	t.Helper()
	registry := sso.NewIdentityProviderRegistry(map[string]sso.IdentityProvider{cbProvider: idp})
	return sso.NewCompleteAuthorizationCommand(
		registry, authRepo, identityRepo, userRepo, sessionRepo, linkRepo,
		&testutil.StubTxManager{}, testutil.FixedClock{Time: cbNow},
	)
}

// defaultInput returns the default CompleteAuthorizationInput with matching states.
func defaultInput() sso.CompleteAuthorizationInput {
	return sso.CompleteAuthorizationInput{
		Provider:    cbProvider,
		Code:        cbCode,
		State:       cbBodyState,
		CookieState: cbCookieState,
	}
}

// --- provider not registered ---

func TestCompleteAuthorization_UnknownProvider_ReturnsError(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		ssomock.NewMockIdentityProvider(ctrl),
	)
	in := defaultInput()
	in.Provider = "unknown"
	_, err := cmd.Execute(context.Background(), in)
	if !errors.Is(err, sso.ErrUnknownIdentityProvider) {
		t.Errorf("expected ErrUnknownIdentityProvider, got %v", err)
	}
}

// --- state mismatch ---

func TestCompleteAuthorization_EmptyCookieState_ReturnsStateMismatch(t *testing.T) {
	ctrl := gomock.NewController(t)
	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		ssoauthmock.NewMockRepository(ctrl),
		ssomock.NewMockIdentityProvider(ctrl),
	)
	in := defaultInput()
	in.CookieState = ""
	_, err := cmd.Execute(context.Background(), in)
	if !errors.Is(err, sso.ErrSSOStateMismatch) {
		t.Errorf("expected ErrSSOStateMismatch, got %v", err)
	}
}

func TestCompleteAuthorization_StateMismatch_ReturnsStateMismatch(t *testing.T) {
	ctrl := gomock.NewController(t)
	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		ssoauthmock.NewMockRepository(ctrl),
		ssomock.NewMockIdentityProvider(ctrl),
	)
	in := defaultInput()
	in.CookieState = "other-state"
	_, err := cmd.Execute(context.Background(), in)
	if !errors.Is(err, sso.ErrSSOStateMismatch) {
		t.Errorf("expected ErrSSOStateMismatch, got %v", err)
	}
}

// --- authorization record errors ---

func TestCompleteAuthorization_AuthorizationNotFound_ReturnsNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).
		Return(nil, ssoauthorization.ErrSSOAuthorizationNotFound)
	// Delete must not be called when the record is not found.

	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		ssomock.NewMockIdentityProvider(ctrl),
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, ssoauthorization.ErrSSOAuthorizationNotFound) {
		t.Errorf("expected ErrSSOAuthorizationNotFound, got %v", err)
	}
}

func TestCompleteAuthorization_AuthorizationExpired_KeepsRowAndReturnsExpired(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	// Expired exactly at cbNow.
	expired, _, err := ssoauthorization.Issue(cbProvider, strings.Repeat("a", 43),
		cbNow.Add(-ssoauthorization.ExpiryDuration))
	if err != nil {
		t.Fatalf("issue authorization: %v", err)
	}
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(expired, nil)
	// The transaction rolls back, so Delete is not called (SPEC-012).

	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		ssomock.NewMockIdentityProvider(ctrl),
	)
	_, err = cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, ssoauthorization.ErrSSOAuthorizationExpired) {
		t.Errorf("expected ErrSSOAuthorizationExpired, got %v", err)
	}
}

func TestCompleteAuthorization_AuthorizationProviderMismatch_KeepsRowAndReturnsError(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	// Issue an authorization for a different provider.
	wrongProvider, _, err := ssoauthorization.Issue("other", strings.Repeat("a", 43), cbNow.Add(-time.Second))
	if err != nil {
		t.Fatalf("issue authorization: %v", err)
	}
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(wrongProvider, nil)
	// The transaction rolls back, so Delete is not called (SPEC-012).

	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		ssomock.NewMockIdentityProvider(ctrl),
	)
	_, err = cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, ssoauthorization.ErrSSOAuthorizationProviderMismatch) {
		t.Errorf("expected ErrSSOAuthorizationProviderMismatch, got %v", err)
	}
}

// --- ExchangeCode failures ---

func TestCompleteAuthorization_ExchangeCodeFails_ReturnsIdPFailed(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), cbCode, auth.CodeVerifier(), auth.Nonce()).
		Return(sso.IdPClaims{}, errCBIdP)

	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("expected ErrIdentityProviderFailed, got %v", err)
	}
}

// An ID token without a subject cannot identify the IdP account, so it is an
// unusable IdP response (502) and no repository is touched (SPEC-012).
func TestCompleteAuthorization_EmptySubject_ReturnsIdPFailed(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: "", Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("expected ErrIdentityProviderFailed, got %v", err)
	}
}

func TestCompleteAuthorization_ExchangeCode_ContextHasDeadline(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	var deadlineSet bool
	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _, _, _ string) (sso.IdPClaims, error) {
			_, ok := ctx.Deadline()
			deadlineSet = ok
			return sso.IdPClaims{}, errCBFail
		})

	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		idp,
	)
	if _, err := cmd.Execute(context.Background(), defaultInput()); !errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("expected ErrIdentityProviderFailed, got %v", err)
	}
	if !deadlineSet {
		t.Error("expected ExchangeCode context to have a deadline")
	}
}

// --- logged_in (identity already linked) ---

func TestCompleteAuthorization_LinkedIdentity_ReturnsLoggedIn(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true, Name: cbAliceName}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identity := buildLinkedIdentity(t)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).Return(identity, nil)

	userRepo := usermock.NewMockRepository(ctrl)
	u := buildUser(t, cbAliceEmail, true)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)

	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().Create(gomock.Any(), cbUserID, gomock.Any(), gomock.Any(), session.IssuedViaSSO).
		Return(sessiontest.New(t, uuid.New(), cbUserID, cbNow), nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo,
		ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	out, err := cmd.Execute(context.Background(), defaultInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != sso.StatusLoggedIn {
		t.Errorf("status = %q, want logged_in", out.Status)
	}
	if out.SessionToken.String() == "" {
		t.Error("expected a non-empty session token")
	}
}

// Linked identity: email_verified=false and email format invalid are still logged in (SPEC-012).
func TestCompleteAuthorization_LinkedIdentity_EmailUnverifiedAndInvalid_StillLoggedIn(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	// email_verified=false and email is not a valid address
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbInvalidEmail, EmailVerified: false, Name: cbAliceName}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identity := buildLinkedIdentity(t)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).Return(identity, nil)

	userRepo := usermock.NewMockRepository(ctrl)
	u := buildUser(t, cbAliceEmail, true)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)

	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().Create(gomock.Any(), cbUserID, gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sessiontest.New(t, uuid.New(), cbUserID, cbNow), nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo,
		ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	out, err := cmd.Execute(context.Background(), defaultInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != sso.StatusLoggedIn {
		t.Errorf("status = %q, want logged_in", out.Status)
	}
}

// Linked identity: account is locked, still logs in (SPEC-012 "セッションとアカウントロック").
func TestCompleteAuthorization_LinkedIdentity_AccountLocked_StillLoggedIn(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identity := buildLinkedIdentity(t)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).Return(identity, nil)

	userRepo := usermock.NewMockRepository(ctrl)
	lockedUntil := cbNow.Add(10 * time.Minute)
	locked, err := user.Restore(user.RestoreParams{
		ID:          cbUserID,
		Email:       cbAliceEmail,
		DisplayName: cbAliceName,
		LockedUntil: &lockedUntil,
	})
	if err != nil {
		t.Fatalf("restore user: %v", err)
	}
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(locked, nil)
	// Update must NOT be called (lock state must not change).

	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().Create(gomock.Any(), cbUserID, gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sessiontest.New(t, uuid.New(), cbUserID, cbNow), nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo,
		ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	out, err := cmd.Execute(context.Background(), defaultInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != sso.StatusLoggedIn {
		t.Errorf("status = %q, want logged_in", out.Status)
	}
}

// --- unlinked: email_verified=false ---

func TestCompleteAuthorization_Unlinked_EmailUnverified_ReturnsEmailUnverified(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	// email_verified=false and email is also invalid; email_verified error wins (SPEC-012).
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbInvalidEmail, EmailVerified: false}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).
		Return(nil, useridentity.ErrUserIdentityNotFound)

	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		identityRepo,
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, sso.ErrSSOEmailUnverified) {
		t.Errorf("expected ErrSSOEmailUnverified, got %v", err)
	}
}

// Unlinked: email_verified=true but email is invalid → ErrIdentityProviderFailed.
func TestCompleteAuthorization_Unlinked_InvalidEmail_ReturnsIdPFailed(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbInvalidEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).
		Return(nil, useridentity.ErrUserIdentityNotFound)

	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		identityRepo,
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("expected ErrIdentityProviderFailed, got %v", err)
	}
}

// --- unlinked: re-check after lock finds the identity (another goroutine won) ---

func TestCompleteAuthorization_Unlinked_RecheckFindsLinked_ReturnsLoggedIn(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true, Name: cbAliceName}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	// First check: not found. After lock (re-check): found.
	gomock.InOrder(
		identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).
			Return(nil, useridentity.ErrUserIdentityNotFound),
	)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), user.Email(cbAliceEmail)).Return(nil)

	identity := buildLinkedIdentity(t)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).Return(identity, nil)

	u := buildUser(t, cbAliceEmail, true)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)

	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().Create(gomock.Any(), cbUserID, gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sessiontest.New(t, uuid.New(), cbUserID, cbNow), nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo,
		ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	out, err := cmd.Execute(context.Background(), defaultInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != sso.StatusLoggedIn {
		t.Errorf("status = %q, want logged_in", out.Status)
	}
}

// LockEmailIgnoringCase must be called before the second FindByProviderSubject.
func TestCompleteAuthorization_Unlinked_LockOrder(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	userRepo := usermock.NewMockRepository(ctrl)

	sessRepo := sessionmock.NewMockRepository(ctrl)
	sessRepo.EXPECT().Create(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sessiontest.New(t, uuid.New(), cbUserID, cbNow), nil).AnyTimes()

	gomock.InOrder(
		identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).
			Return(nil, useridentity.ErrUserIdentityNotFound),
		userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), user.Email(cbAliceEmail)).Return(nil),
		identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).
			Return(nil, useridentity.ErrUserIdentityNotFound),
		userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), user.Email(cbAliceEmail)).
			Return([]user.User{}, nil),
		userRepo.EXPECT().CreateWithoutPassword(gomock.Any(), user.Email(cbAliceEmail), gomock.Any()).
			Return(buildUser(t, cbAliceEmail, false), nil),
		identityRepo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil),
	)

	cmd := buildCmd(t, userRepo, identityRepo, sessRepo,
		ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	if _, err := cmd.Execute(context.Background(), defaultInput()); err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

// --- unlinked: 2+ email matches → conflict ---

func TestCompleteAuthorization_Unlinked_TwoEmailMatches_ReturnsConflict(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	u1 := buildUser(t, cbAliceEmail, true)
	u2 := buildUser(t, "Alice@example.com", true)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).
		Return([]user.User{u1, u2}, nil)

	cmd := buildCmd(t,
		userRepo, identityRepo,
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo, idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, sso.ErrSSOEmailAnotherMethod) {
		t.Errorf("expected ErrSSOEmailAnotherMethod, got %v", err)
	}
}

// --- unlinked: 0 email matches → registered ---

func TestCompleteAuthorization_Unlinked_NoMatch_ReturnsRegistered(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true, Name: cbAliceName}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, cbSubABC).
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{}, nil)
	newUser := buildUser(t, cbAliceEmail, false)
	userRepo.EXPECT().CreateWithoutPassword(gomock.Any(), user.Email(cbAliceEmail), cbAliceName).
		Return(newUser, nil)

	identityRepo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)

	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().Create(gomock.Any(), cbUserID, gomock.Any(), gomock.Any(), session.IssuedViaSSO).
		Return(sessiontest.New(t, uuid.New(), cbUserID, cbNow), nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo,
		ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	out, err := cmd.Execute(context.Background(), defaultInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != sso.StatusRegistered {
		t.Errorf("status = %q, want registered", out.Status)
	}
	if out.SessionToken.String() == "" {
		t.Error("expected a non-empty session token")
	}
}

// Display name: name is 51 runes → use local part of email.
func TestCompleteAuthorization_Unlinked_NoMatch_LongName_UsesLocalPart(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	longName := strings.Repeat("a", 51)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true, Name: longName}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{}, nil)
	newUser := buildUser(t, cbAliceEmail, false)
	// Display name should be "alice" (the local part).
	userRepo.EXPECT().CreateWithoutPassword(gomock.Any(), gomock.Any(), "alice").Return(newUser, nil)

	identityRepo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().Create(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sessiontest.New(t, uuid.New(), cbUserID, cbNow), nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo,
		ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// ErrEmailTaken during CreateWithoutPassword → wrapped ErrIdentityProviderFailed.
func TestCompleteAuthorization_Unlinked_CreateEmailTaken_ReturnsIdPFailed(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{}, nil)
	userRepo.EXPECT().CreateWithoutPassword(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, user.ErrEmailTaken)

	cmd := buildCmd(t,
		userRepo, identityRepo,
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo, idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("expected ErrIdentityProviderFailed, got %v", err)
	}
}

// ErrIdentityAlreadyLinked during Create → wrapped ErrIdentityProviderFailed.
func TestCompleteAuthorization_Unlinked_IdentityAlreadyLinked_ReturnsIdPFailed(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{}, nil)
	newUser := buildUser(t, cbAliceEmail, false)
	userRepo.EXPECT().CreateWithoutPassword(gomock.Any(), gomock.Any(), gomock.Any()).Return(newUser, nil)
	identityRepo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(useridentity.ErrIdentityAlreadyLinked)

	cmd := buildCmd(t,
		userRepo, identityRepo,
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo, idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("expected ErrIdentityProviderFailed, got %v", err)
	}
}

// A database failure during registration is an internal error, not an IdP
// error: only unique violations map to 502 (SPEC-012).
func TestCompleteAuthorization_Unlinked_CreateUserDBError_ReturnsInternalError(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	dbErr := errCBFail
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{}, nil)
	userRepo.EXPECT().CreateWithoutPassword(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, dbErr)

	cmd := buildCmd(t,
		userRepo, identityRepo,
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo, idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, dbErr) {
		t.Errorf("expected the database error, got %v", err)
	}
	if errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("database error must not be reported as ErrIdentityProviderFailed: %v", err)
	}
}

func TestCompleteAuthorization_Unlinked_CreateIdentityDBError_ReturnsInternalError(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	dbErr := errCBFail
	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{}, nil)
	newUser := buildUser(t, cbAliceEmail, false)
	userRepo.EXPECT().CreateWithoutPassword(gomock.Any(), gomock.Any(), gomock.Any()).Return(newUser, nil)
	identityRepo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(dbErr)

	cmd := buildCmd(t,
		userRepo, identityRepo,
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo, idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, dbErr) {
		t.Errorf("expected the database error, got %v", err)
	}
	if errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("database error must not be reported as ErrIdentityProviderFailed: %v", err)
	}
}

// --- unlinked: 1 match without password → conflict ---

func TestCompleteAuthorization_Unlinked_OneMatchNoPassword_ReturnsConflict(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	// User without password (passwordless SSO account).
	u := buildUser(t, cbAliceEmail, false)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{u}, nil)

	cmd := buildCmd(t,
		userRepo, identityRepo,
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo, idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, sso.ErrSSOEmailAnotherMethod) {
		t.Errorf("expected ErrSSOEmailAnotherMethod, got %v", err)
	}
}

// 1 match, same IdP already linked → conflict.
func TestCompleteAuthorization_Unlinked_OneMatch_SameIdPLinked_ReturnsConflict(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: "sub-new", Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, "sub-new").
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	u := buildUser(t, cbAliceEmail, true) // has password
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{u}, nil)

	// Same IdP already linked to this account → conflict.
	existingLink := buildLinkedIdentity(t)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).Return(existingLink, nil)

	cmd := buildCmd(t,
		userRepo, identityRepo,
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo, idp,
	)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if !errors.Is(err, sso.ErrSSOEmailAnotherMethod) {
		t.Errorf("expected ErrSSOEmailAnotherMethod, got %v", err)
	}
}

// 1 match, password present, no same-IdP link → link_required.
func TestCompleteAuthorization_Unlinked_OneMatch_WithPassword_ReturnsLinkRequired(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: "sub-new", Email: cbAliceEmail, EmailVerified: true}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), cbProvider, "sub-new").
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	u := buildUser(t, cbAliceEmail, true)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{u}, nil)

	// No same-IdP link.
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).
		Return(nil, useridentity.ErrUserIdentityNotFound)

	linkRepo := ssolinkrequestmock.NewMockRepository(ctrl)
	linkRepo.EXPECT().ReplaceForUser(gomock.Any(), gomock.Any()).Return(nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionmock.NewMockRepository(ctrl), linkRepo, authRepo, idp)
	out, err := cmd.Execute(context.Background(), defaultInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != sso.StatusLinkRequired {
		t.Errorf("status = %q, want link_required", out.Status)
	}
	if out.LinkToken.String() == "" {
		t.Error("expected a non-empty link token")
	}
	if out.Email != user.Email(cbAliceEmail) {
		t.Errorf("Email = %q, want alice@example.com", out.Email)
	}
}

// --- display name boundary values ---

func TestCompleteAuthorization_Unlinked_NoMatch_LocalPart51Chars_TruncatesTo50(t *testing.T) {
	ctrl := gomock.NewController(t)
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	auth := buildAuthorizationForCB(t)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)

	longLocal := strings.Repeat("x", 51)
	email := longLocal + "@example.com"
	idp := ssomock.NewMockIdentityProvider(ctrl)
	claims := sso.IdPClaims{Subject: cbSubABC, Email: email, EmailVerified: true, Name: ""}
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(claims, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByProviderSubject(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, useridentity.ErrUserIdentityNotFound).Times(2)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	userRepo.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return([]user.User{}, nil)
	newUser := buildUser(t, email, false)
	want50 := strings.Repeat("x", 50)
	userRepo.EXPECT().CreateWithoutPassword(gomock.Any(), gomock.Any(), want50).Return(newUser, nil)

	identityRepo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().Create(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sessiontest.New(t, uuid.New(), cbUserID, cbNow), nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo,
		ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err := cmd.Execute(context.Background(), defaultInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// --- reauth tests ---

// buildReauthAuthorization returns a valid SSOAuthorization for cbProvider with PurposeReauth.
func buildReauthAuthorization(t *testing.T) ssoauthorization.SSOAuthorization {
	t.Helper()
	a, _, err := ssoauthorization.IssueForReauth(cbProvider, strings.Repeat("a", 43), cbUserID, cbNow)
	if err != nil {
		t.Fatalf("issue reauth authorization: %v", err)
	}
	return a
}

// buildSession returns a session for cbUserID.
func buildSession(t *testing.T) session.Session {
	t.Helper()
	return sessiontest.New(t, uuid.New(), cbUserID, cbNow.Add(24*time.Hour))
}

// cbSessionToken is the plaintext session token for reauth tests.
const cbSessionToken = "plain-session-token-for-reauth"

// reauthInput builds a CompleteAuthorizationInput with the session token.
func reauthCallbackInput() sso.CompleteAuthorizationInput {
	return sso.CompleteAuthorizationInput{
		Provider:     cbProvider,
		Code:         cbCode,
		State:        cbBodyState,
		CookieState:  cbCookieState,
		SessionToken: cbSessionToken,
	}
}

// setupReauthAuthMocks sets up the authRepo mock for a consumed reauth authorization.
func setupReauthAuthMocks(ctrl *gomock.Controller, auth ssoauthorization.SSOAuthorization) *ssoauthmock.MockRepository {
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	authRepo.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil)
	return authRepo
}

func TestCompleteAuthorizationCommand_Reauth_Success_MarksReauthenticatedAndReturnsStatus(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false) // passwordless
	sess := buildSession(t)

	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	sessionRepo.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)

	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)
	userRepo.EXPECT().FindByIDForUpdate(gomock.Any(), cbUserID).Return(u, nil)

	identity, err := useridentity.New(cbUserID, cbProvider, cbSubABC, cbNow)
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).Return(identity, nil)

	authTime := cbNow // freshly authenticated
	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), cbCode, auth.CodeVerifier(), auth.Nonce()).
		Return(sso.IdPClaims{Subject: cbSubABC, AuthTime: &authTime}, nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	out, err := cmd.Execute(context.Background(), reauthCallbackInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != sso.StatusReauthenticated {
		t.Errorf("Status = %q, want reauthenticated", out.Status)
	}
	if out.Purpose != ssoauthorization.PurposeReauth {
		t.Errorf("Purpose = %q, want reauth", out.Purpose)
	}
	if out.SessionToken.String() != "" {
		t.Error("SessionToken must be empty for reauth")
	}
	if out.LinkToken.String() != "" {
		t.Error("LinkToken must be empty for reauth")
	}
	if out.Email != "" {
		t.Error("Email must be empty for reauth")
	}
}

func TestCompleteAuthorizationCommand_Reauth_SessionMissing_Returns401(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	in := sso.CompleteAuthorizationInput{
		Provider:     cbProvider,
		Code:         cbCode,
		State:        cbBodyState,
		CookieState:  cbCookieState,
		SessionToken: "", // empty = not sent
	}
	cmd := buildCmd(t, usermock.NewMockRepository(ctrl), useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl), ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo, ssomock.NewMockIdentityProvider(ctrl))
	_, err := cmd.Execute(context.Background(), in)
	if !errors.Is(err, sso.ErrReauthUnauthorized) {
		t.Errorf("expected ErrReauthUnauthorized, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_SessionNotFound_Returns401(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(nil, nil)

	cmd := buildCmd(t, usermock.NewMockRepository(ctrl), useridentitymock.NewMockRepository(ctrl),
		sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, ssomock.NewMockIdentityProvider(ctrl))
	_, err := cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthUnauthorized) {
		t.Errorf("expected ErrReauthUnauthorized, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_UserMismatch_ReturnsStateInvalid(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	otherUserID := uuid.MustParse("00000000-0000-0000-0000-000000000099")
	sess := sessiontest.New(t, uuid.New(), otherUserID, cbNow.Add(24*time.Hour))
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)

	otherUser, err := user.Restore(user.RestoreParams{
		ID: otherUserID, Email: user.Email("other@example.com"), DisplayName: "Other",
	})
	if err != nil {
		t.Fatalf("restore user: %v", err)
	}
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), otherUserID).Return(otherUser, nil)

	cmd := buildCmd(t, userRepo, useridentitymock.NewMockRepository(ctrl),
		sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, ssomock.NewMockIdentityProvider(ctrl))
	_, err = cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthSessionUserMismatch) {
		t.Errorf("expected ErrReauthSessionUserMismatch, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_UserHasPasswordAtEntry_ReturnsPasswordSet(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, true) // has password
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)

	cmd := buildCmd(t, userRepo, useridentitymock.NewMockRepository(ctrl),
		sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, ssomock.NewMockIdentityProvider(ctrl))
	_, err := cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthPasswordSet) {
		t.Errorf("expected ErrReauthPasswordSet, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_IdPFails_ReturnsIdPError(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false)
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(sso.IdPClaims{}, errCBIdP)

	cmd := buildCmd(t, userRepo, useridentitymock.NewMockRepository(ctrl),
		sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err := cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrIdentityProviderFailed) {
		t.Errorf("expected ErrIdentityProviderFailed, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_IdentityNotLinked_ReturnsIdentityMismatch(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false)
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)

	authTime := cbNow
	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sso.IdPClaims{Subject: cbSubABC, AuthTime: &authTime}, nil)

	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).
		Return(nil, useridentity.ErrUserIdentityNotFound)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err := cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthIdentityMismatch) {
		t.Errorf("expected ErrReauthIdentityMismatch, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_IdentitySubjectDiffers_ReturnsIdentityMismatch(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false)
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)

	// claims has a different subject from the linked identity
	authTime := cbNow
	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sso.IdPClaims{Subject: "other-sub", AuthTime: &authTime}, nil)

	// linked identity has cbSubABC
	identity, err := useridentity.New(cbUserID, cbProvider, cbSubABC, cbNow)
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).Return(identity, nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err = cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthIdentityMismatch) {
		t.Errorf("expected ErrReauthIdentityMismatch, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_AuthTimeMissing_ReturnsStale(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false)
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)

	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sso.IdPClaims{Subject: cbSubABC, AuthTime: nil}, nil) // no auth_time

	identity, err := useridentity.New(cbUserID, cbProvider, cbSubABC, cbNow)
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).Return(identity, nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err = cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthStale) {
		t.Errorf("expected ErrReauthStale, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_AuthTimeTooOld_ReturnsStale(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false)
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)

	// 61 seconds before authz.CreatedAt → stale
	staleTime := cbNow.Add(-61 * time.Second)
	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sso.IdPClaims{Subject: cbSubABC, AuthTime: &staleTime}, nil)

	identity, err := useridentity.New(cbUserID, cbProvider, cbSubABC, cbNow)
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).Return(identity, nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err = cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthStale) {
		t.Errorf("expected ErrReauthStale, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_AuthTimeExactlyOneMinuteBefore_IsAccepted(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false)
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	sessionRepo.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)
	userRepo.EXPECT().FindByIDForUpdate(gomock.Any(), cbUserID).Return(u, nil)

	// Exactly 1 minute before CreatedAt → accepted (boundary value, SPEC-014)
	exactlyAtBoundary := cbNow.Add(-time.Minute)
	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sso.IdPClaims{Subject: cbSubABC, AuthTime: &exactlyAtBoundary}, nil)

	identity, err := useridentity.New(cbUserID, cbProvider, cbSubABC, cbNow)
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).Return(identity, nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	out, err := cmd.Execute(context.Background(), reauthCallbackInput())
	if err != nil {
		t.Fatalf("unexpected error at boundary: %v", err)
	}
	if out.Status != sso.StatusReauthenticated {
		t.Errorf("Status = %q, want reauthenticated", out.Status)
	}
}

func TestCompleteAuthorizationCommand_Reauth_UserDeletedDuringExchange_Returns401(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false)
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)
	// FindByIDForUpdate returns not found (user withdrew during exchange)
	userRepo.EXPECT().FindByIDForUpdate(gomock.Any(), cbUserID).Return(nil, user.ErrUserNotFound)

	authTime := cbNow
	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sso.IdPClaims{Subject: cbSubABC, AuthTime: &authTime}, nil)

	identity, err := useridentity.New(cbUserID, cbProvider, cbSubABC, cbNow)
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).Return(identity, nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err = cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthUnauthorized) {
		t.Errorf("expected ErrReauthUnauthorized, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_PasswordSetDuringExchange_ReturnsPasswordSet(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false) // no password at entry
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)
	// After exchange, the user has a password (set during ExchangeCode)
	lockedUser := buildUser(t, cbAliceEmail, true)
	userRepo.EXPECT().FindByIDForUpdate(gomock.Any(), cbUserID).Return(lockedUser, nil)

	authTime := cbNow
	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sso.IdPClaims{Subject: cbSubABC, AuthTime: &authTime}, nil)

	identity, err := useridentity.New(cbUserID, cbProvider, cbSubABC, cbNow)
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).Return(identity, nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err = cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthPasswordSet) {
		t.Errorf("expected ErrReauthPasswordSet, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_SessionDeletedDuringTx_Returns401(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)
	authRepo := setupReauthAuthMocks(ctrl, auth)

	u := buildUser(t, cbAliceEmail, false)
	sess := buildSession(t)
	sessionRepo := sessionmock.NewMockRepository(ctrl)
	sessionRepo.EXPECT().FindActiveByTokenHash(gomock.Any(), gomock.Any()).Return(sess, nil)
	// sessionRepo.Update returns ErrSessionNotFound (session deleted during tx)
	sessionRepo.EXPECT().Update(gomock.Any(), gomock.Any()).Return(session.ErrSessionNotFound)
	userRepo := usermock.NewMockRepository(ctrl)
	userRepo.EXPECT().FindByID(gomock.Any(), cbUserID).Return(u, nil)
	userRepo.EXPECT().FindByIDForUpdate(gomock.Any(), cbUserID).Return(u, nil)

	authTime := cbNow
	idp := ssomock.NewMockIdentityProvider(ctrl)
	idp.EXPECT().ExchangeCode(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(sso.IdPClaims{Subject: cbSubABC, AuthTime: &authTime}, nil)

	identity, err := useridentity.New(cbUserID, cbProvider, cbSubABC, cbNow)
	if err != nil {
		t.Fatalf("new identity: %v", err)
	}
	identityRepo := useridentitymock.NewMockRepository(ctrl)
	identityRepo.EXPECT().FindByUserIDAndProvider(gomock.Any(), cbUserID, cbProvider).Return(identity, nil)

	cmd := buildCmd(t, userRepo, identityRepo, sessionRepo, ssolinkrequestmock.NewMockRepository(ctrl), authRepo, idp)
	_, err = cmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, sso.ErrReauthUnauthorized) {
		t.Errorf("expected ErrReauthUnauthorized, got %v", err)
	}
}

func TestCompleteAuthorizationCommand_Reauth_AuthzExpired_UCKeepsPurpose(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := buildReauthAuthorization(t)

	// expired authorization
	authRepo := ssoauthmock.NewMockRepository(ctrl)
	authRepo.EXPECT().FindByStateHashForUpdate(gomock.Any(), gomock.Any()).Return(auth, nil)
	// authRepo.Delete should NOT be called (rollback on Verify failure)

	cmd := buildCmd(t,
		usermock.NewMockRepository(ctrl),
		useridentitymock.NewMockRepository(ctrl),
		sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		authRepo,
		ssomock.NewMockIdentityProvider(ctrl),
	)

	// Use an expired time
	expiredNow := cbNow.Add(ssoauthorization.ExpiryDuration + time.Second)
	registry := sso.NewIdentityProviderRegistry(
		map[string]sso.IdentityProvider{cbProvider: ssomock.NewMockIdentityProvider(ctrl)})
	expiredCmd := sso.NewCompleteAuthorizationCommand(
		registry, authRepo, useridentitymock.NewMockRepository(ctrl),
		usermock.NewMockRepository(ctrl), sessionmock.NewMockRepository(ctrl),
		ssolinkrequestmock.NewMockRepository(ctrl),
		&testutil.StubTxManager{}, testutil.FixedClock{Time: expiredNow},
	)
	_ = cmd // suppress unused warning
	out, err := expiredCmd.Execute(context.Background(), reauthCallbackInput())
	if !errors.Is(err, ssoauthorization.ErrSSOAuthorizationExpired) {
		t.Errorf("expected ErrSSOAuthorizationExpired, got %v", err)
	}
	if out.Purpose != ssoauthorization.PurposeReauth {
		t.Errorf("Purpose = %q, want reauth (must be preserved for metrics)", out.Purpose)
	}
}
