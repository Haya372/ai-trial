package sso_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	notificationmock "github.com/Haya372/ai-trial/backend/domain/emailnotification/generated"
	"github.com/Haya372/ai-trial/backend/domain/session"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	ssolinkrequestmock "github.com/Haya372/ai-trial/backend/domain/ssolinkrequest/generated"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	tfcmock "github.com/Haya372/ai-trial/backend/domain/twofactorcredential/generated"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	useridentitymock "github.com/Haya372/ai-trial/backend/domain/useridentity/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

const (
	linkTestEmail    = "alice@example.com"
	linkTestOrigin   = "http://localhost:5173"
	linkTestPassword = "SecurePass1!"
	linkTestProvider = "mock-provider"
	linkTestSubject  = "sub-alice"
)

type linkFixture struct {
	ctrl     *gomock.Controller
	linkRepo *ssolinkrequestmock.MockRepository
	userRepo *usermock.MockRepository
	idRepo   *useridentitymock.MockRepository
	sessRepo *sessionmock.MockRepository
	notifs   *notificationmock.MockRepository
	creds    *tfcmock.MockRepository
	cipher   twofactortest.Cipher
	secret   totp.Secret
	tx       *recordingTxSSO
	cmd      *sso.LinkIdentityCommand
	token    ssolinkrequest.Token
	req      ssolinkrequest.SSOLinkRequest
	userID   uuid.UUID
	userHash string
}

// recordingTxSSO is a recording transaction manager for sso tests,
// separate from auth_test's recordingTx to avoid name collision.
type recordingTxSSO struct {
	calls  int
	result error
}

func (r *recordingTxSSO) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	r.calls++
	r.result = fn(context.WithValue(ctx, ssoTxKey{}, true))
	return r.result
}

type ssoTxKey struct{}

type inSSOTxMatcher struct{}

func (inSSOTxMatcher) Matches(x any) bool {
	ctx, ok := x.(context.Context)
	return ok && ctx.Value(ssoTxKey{}) == true
}

func (inSSOTxMatcher) String() string { return "context inside the SSO transaction" }

func newLinkFixture(t *testing.T) *linkFixture {
	t.Helper()
	ctrl := gomock.NewController(t)

	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry: %v", err)
	}
	origin, err := authuc.NewWebAppOrigin(linkTestOrigin)
	if err != nil {
		t.Fatalf("NewWebAppOrigin: %v", err)
	}

	token := ssolinkrequest.NewToken("plain-link-token-for-test")
	userID := uuid.New()

	p, err := user.NewPassword(linkTestPassword)
	if err != nil {
		t.Fatalf("NewPassword: %v", err)
	}
	userHash := p.Hash()

	req, err := ssolinkrequest.Restore(ssolinkrequest.RestoreParams{
		TokenHash: token.Hash(),
		UserID:    userID,
		Provider:  linkTestProvider,
		Subject:   linkTestSubject,
		Email:     user.Email(linkTestEmail),
		ExpiresAt: linkNow.Add(ssolinkrequest.ExpiryDuration),
		CreatedAt: linkNow,
	})
	if err != nil {
		t.Fatalf("Restore link request: %v", err)
	}

	lr := ssolinkrequestmock.NewMockRepository(ctrl)
	ur := usermock.NewMockRepository(ctrl)
	ir := useridentitymock.NewMockRepository(ctrl)
	sr := sessionmock.NewMockRepository(ctrl)
	nr := notificationmock.NewMockRepository(ctrl)
	cr := tfcmock.NewMockRepository(ctrl)
	cipher := twofactortest.Cipher{Current: 1}
	secret, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret: %v", err)
	}

	tx := &recordingTxSSO{}
	cmd := sso.NewLinkIdentityCommand(
		lr, ur, ir, sr, nr, cr, tx, testutil.FixedClock{Time: linkNow}, cipher, registry, origin,
	)

	return &linkFixture{
		ctrl:     ctrl,
		linkRepo: lr,
		userRepo: ur,
		idRepo:   ir,
		sessRepo: sr,
		notifs:   nr,
		creds:    cr,
		cipher:   cipher,
		secret:   secret,
		tx:       tx,
		cmd:      cmd,
		token:    token,
		req:      req,
		userID:   userID,
		userHash: userHash,
	}
}

func (f *linkFixture) storedUser(t *testing.T, failedCount int, lockedUntil *time.Time) user.User {
	t.Helper()
	u, err := user.Restore(user.RestoreParams{
		ID:               f.userID,
		Email:            user.Email(linkTestEmail),
		DisplayName:      "Alice",
		PasswordHash:     f.userHash,
		FailedLoginCount: failedCount,
		LockedUntil:      lockedUntil,
	})
	if err != nil {
		t.Fatalf("Restore user: %v", err)
	}
	return u
}

func (f *linkFixture) execute(password string) (sso.LinkIdentityOutput, error) {
	return f.executeWithCode(password, "")
}

func (f *linkFixture) executeWithCode(password, code string) (sso.LinkIdentityOutput, error) {
	return f.cmd.Execute(context.Background(), sso.LinkIdentityInput{
		Token:    f.token,
		Password: password,
		Code:     code,
	})
}

// expectTwoFactorDisabled sets up the credential lock to find no credential.
func (f *linkFixture) expectTwoFactorDisabled() {
	f.creds.EXPECT().FindByUserIDForUpdate(inSSOTxMatcher{}, f.userID).Return(nil, tfc.ErrTwoFactorNotEnabled)
}

// expectPreTxLookups sets up the standard FindByTokenHash + FindByID expectations
// outside the transaction, returning the user.
func (f *linkFixture) expectPreTxLookups(t *testing.T, u user.User) {
	t.Helper()
	f.linkRepo.EXPECT().FindByTokenHash(gomock.Not(inSSOTxMatcher{}), f.token.Hash()).Return(f.req, nil)
	f.userRepo.EXPECT().FindByID(gomock.Not(inSSOTxMatcher{}), f.userID).Return(u, nil)
}

// expectTxLocks sets up the row locks inside tx for an account without
// two-factor authentication.
func (f *linkFixture) expectTxLocks(t *testing.T, u user.User) {
	t.Helper()
	f.expectUserAndRequestLocks(u)
	f.expectTwoFactorDisabled()
}

func (f *linkFixture) expectUserAndRequestLocks(u user.User) {
	f.userRepo.EXPECT().FindByIDForUpdate(inSSOTxMatcher{}, f.userID).Return(u, nil)
	f.linkRepo.EXPECT().FindByTokenHashForUpdate(inSSOTxMatcher{}, f.token.Hash()).Return(f.req, nil)
}

func TestLinkIdentityCommand_Execute_EmptyPassword_ReturnsValidationError(t *testing.T) {
	f := newLinkFixture(t)

	_, err := f.cmd.Execute(context.Background(), sso.LinkIdentityInput{Token: f.token, Password: ""})

	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got %T: %v", err, err)
	}
	if len(ve.Details) != 1 || ve.Details[0].Field != "password" || ve.Details[0].Code != "REQUIRED" {
		t.Errorf("unexpected details: %+v", ve.Details)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
	}
}

func TestLinkIdentityCommand_Execute_LinkRequestNotFound_ReturnsNotFoundError(t *testing.T) {
	f := newLinkFixture(t)
	f.linkRepo.EXPECT().FindByTokenHash(gomock.Any(), f.token.Hash()).Return(nil, ssolinkrequest.ErrSSOLinkRequestNotFound)

	_, err := f.execute(linkTestPassword)

	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		t.Errorf("expected ErrSSOLinkRequestNotFound, got %v", err)
	}
}

func TestLinkIdentityCommand_Execute_LinkRequestExpired_ReturnsExpiredError(t *testing.T) {
	f := newLinkFixture(t)
	expiredReq, err := ssolinkrequest.Restore(ssolinkrequest.RestoreParams{
		TokenHash: f.token.Hash(),
		UserID:    f.userID,
		Provider:  linkTestProvider,
		Subject:   linkTestSubject,
		Email:     user.Email(linkTestEmail),
		ExpiresAt: linkNow.Add(-time.Second),
		CreatedAt: linkNow.Add(-ssolinkrequest.ExpiryDuration - time.Second),
	})
	if err != nil {
		t.Fatalf("Restore expired request: %v", err)
	}
	f.linkRepo.EXPECT().FindByTokenHash(gomock.Any(), f.token.Hash()).Return(expiredReq, nil)

	out, err := f.execute(linkTestPassword)

	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestExpired) {
		t.Errorf("expected ErrSSOLinkRequestExpired, got %v", err)
	}
	if out.Provider != linkTestProvider {
		t.Errorf("Provider = %q, want %q (set before returning expired error)", out.Provider, linkTestProvider)
	}
}

func TestLinkIdentityCommand_Execute_UserDeleted_ReturnsNotFoundError(t *testing.T) {
	f := newLinkFixture(t)
	f.linkRepo.EXPECT().FindByTokenHash(gomock.Any(), f.token.Hash()).Return(f.req, nil)
	f.userRepo.EXPECT().FindByID(gomock.Any(), f.userID).Return(nil, user.ErrUserNotFound)

	_, err := f.execute(linkTestPassword)

	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		t.Errorf("expected ErrSSOLinkRequestNotFound (from user not found), got %v", err)
	}
}

func TestLinkIdentityCommand_Execute_AccountLocked_ReturnsLockedError(t *testing.T) {
	f := newLinkFixture(t)
	lockedUntil := linkNow.Add(time.Minute)
	u := f.storedUser(t, 0, &lockedUntil)

	f.expectPreTxLookups(t, u)
	f.expectTxLocks(t, u)

	out, err := f.execute(linkTestPassword)

	if !errors.Is(err, sso.ErrLinkAccountLocked) {
		t.Errorf("expected ErrLinkAccountLocked, got %v", err)
	}
	if f.tx.result != nil {
		t.Errorf("tx returned %v, want nil so the commit happens without changes", f.tx.result)
	}
	if out.Provider != linkTestProvider {
		t.Errorf("Provider = %q, want %q", out.Provider, linkTestProvider)
	}
}

func TestLinkIdentityCommand_Execute_PasswordChangedDuringComparison_ReturnsMismatch(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)

	// Pre-tx lookups use original user
	f.linkRepo.EXPECT().FindByTokenHash(gomock.Any(), f.token.Hash()).Return(f.req, nil)
	f.userRepo.EXPECT().FindByID(gomock.Any(), f.userID).Return(u, nil)

	// In-tx, the password hash has changed (simulating a concurrent password reset)
	otherPass, err := user.NewPassword("OtherPass2@")
	if err != nil {
		t.Fatalf("NewPassword: %v", err)
	}
	changedUser, err := user.Restore(user.RestoreParams{
		ID: f.userID, Email: user.Email(linkTestEmail), DisplayName: "Alice",
		PasswordHash: otherPass.Hash(),
	})
	if err != nil {
		t.Fatalf("Restore changed user: %v", err)
	}
	f.expectTxLocks(t, changedUser)

	_, err = f.execute(linkTestPassword)

	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
	if f.tx.result != nil {
		t.Errorf("tx returned %v, want nil so the commit happens without changes", f.tx.result)
	}
}

func TestLinkIdentityCommand_Execute_WrongPassword_CountsFailureAndKeepsLinkRequest(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 1, nil)

	f.expectPreTxLookups(t, u)
	f.expectTxLocks(t, u)

	var updated user.User
	f.userRepo.EXPECT().Update(inSSOTxMatcher{}, gomock.Any()).DoAndReturn(func(_ context.Context, uu user.User) error {
		updated = uu
		return nil
	})

	_, err := f.execute("WrongPass1!")

	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("expected ErrPasswordMismatch, got %v", err)
	}
	if f.tx.result != nil {
		t.Errorf("tx returned %v, want nil so failure is counted", f.tx.result)
	}
	if updated.FailedLoginCount() != 2 {
		t.Errorf("FailedLoginCount() = %d, want 2", updated.FailedLoginCount())
	}
}

func TestLinkIdentityCommand_Execute_FifthWrongPassword_LocksAndKeepsLinkRequest(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 4, nil)

	f.expectPreTxLookups(t, u)
	f.expectTxLocks(t, u)
	var updated user.User
	f.userRepo.EXPECT().Update(inSSOTxMatcher{}, gomock.Any()).DoAndReturn(func(_ context.Context, uu user.User) error {
		updated = uu
		return nil
	})
	var n emailnotification.EmailNotification
	f.notifs.EXPECT().Create(inSSOTxMatcher{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, got emailnotification.EmailNotification) error {
			n = got
			return nil
		})
	// DeleteByTokenHash must NOT be called: the link request stays so the user can retry

	_, err := f.execute("WrongPass1!")

	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("expected ErrPasswordMismatch, got %v", err)
	}
	if f.tx.result != nil {
		t.Errorf("tx returned %v, want nil so lock commits", f.tx.result)
	}
	wantLockedUntil := linkNow.Add(user.LockDuration)
	if got := updated.LockedUntil(); got == nil || !got.Equal(wantLockedUntil) {
		t.Errorf("LockedUntil() = %v, want %v", got, wantLockedUntil)
	}
	if n == nil {
		t.Fatal("no account_locked email was requested")
	}
	if n.Kind() != emailnotification.EmailKindAccountLocked {
		t.Errorf("Kind() = %q, want %q", n.Kind(), emailnotification.EmailKindAccountLocked)
	}
	if n.UserID() != u.ID() || n.Recipient().String() != linkTestEmail {
		t.Errorf("UserID(), Recipient() = %v, %q, want %v, %q", n.UserID(), n.Recipient(), u.ID(), linkTestEmail)
	}
	if !n.RequestedAt().Equal(linkNow) {
		t.Errorf("RequestedAt() = %v, want %v", n.RequestedAt(), linkNow)
	}
	params := n.TemplateParams().Values()
	if want := linkTestOrigin + "/password-reset/request"; len(params) != 1 || params["resetRequestUrl"] != want {
		t.Errorf("TemplateParams() = %v, want only resetRequestUrl=%q", params, want)
	}
}

func TestLinkIdentityCommand_Execute_Success_CreatesIdentityAndSession(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)

	f.expectPreTxLookups(t, u)
	f.expectTxLocks(t, u)
	f.idRepo.EXPECT().Create(inSSOTxMatcher{}, gomock.Any()).Return(nil)
	f.linkRepo.EXPECT().DeleteByTokenHash(inSSOTxMatcher{}, f.token.Hash()).Return(nil)
	storedHash := captureSessionCreateSSO(f.sessRepo, f.userID, linkNow)

	out, err := f.execute(linkTestPassword)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Auth == nil {
		t.Fatal("Auth = nil, want non-nil on success")
	}
	if out.Auth.User.ID() != f.userID {
		t.Errorf("User.ID() = %v, want %v", out.Auth.User.ID(), f.userID)
	}
	if out.Auth.SessionToken.String() == "" {
		t.Error("SessionToken empty")
	}
	if storedHash.String() != out.Auth.SessionToken.Hash().String() {
		t.Errorf("stored hash %q, want hash of token %q", storedHash, out.Auth.SessionToken.Hash())
	}
	if out.Provider != linkTestProvider {
		t.Errorf("Provider = %q, want %q", out.Provider, linkTestProvider)
	}
}

func TestLinkIdentityCommand_Execute_Success_WithFailures_ClearsFailures(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 2, nil)

	f.expectPreTxLookups(t, u)
	f.expectTxLocks(t, u)
	f.idRepo.EXPECT().Create(inSSOTxMatcher{}, gomock.Any()).Return(nil)
	f.linkRepo.EXPECT().DeleteByTokenHash(inSSOTxMatcher{}, f.token.Hash()).Return(nil)
	var updated user.User
	f.userRepo.EXPECT().Update(inSSOTxMatcher{}, gomock.Any()).DoAndReturn(func(_ context.Context, uu user.User) error {
		updated = uu
		return nil
	})
	captureSessionCreateSSO(f.sessRepo, f.userID, linkNow)

	if _, err := f.execute(linkTestPassword); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.FailedLoginCount() != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", updated.FailedLoginCount())
	}
}

func TestLinkIdentityCommand_Execute_Success_NoFailures_SkipsClearFailures(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)

	f.expectPreTxLookups(t, u)
	f.expectTxLocks(t, u)
	f.idRepo.EXPECT().Create(inSSOTxMatcher{}, gomock.Any()).Return(nil)
	f.linkRepo.EXPECT().DeleteByTokenHash(inSSOTxMatcher{}, f.token.Hash()).Return(nil)
	captureSessionCreateSSO(f.sessRepo, f.userID, linkNow)
	// Update must NOT be called when there are no failures to clear

	if _, err := f.execute(linkTestPassword); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLinkIdentityCommand_Execute_IdentityAlreadyLinked_ReturnsConflict(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)

	f.expectPreTxLookups(t, u)
	f.expectTxLocks(t, u)
	f.idRepo.EXPECT().Create(inSSOTxMatcher{}, gomock.Any()).Return(useridentity.ErrIdentityAlreadyLinked)
	// DeleteByTokenHash and session Create must NOT be called on conflict

	_, err := f.execute(linkTestPassword)

	if !errors.Is(err, useridentity.ErrIdentityAlreadyLinked) {
		t.Errorf("expected ErrIdentityAlreadyLinked, got %v", err)
	}
}

func TestLinkIdentityCommand_Execute_UserDeletedInsideTx_ReturnsNotFoundError(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)

	f.linkRepo.EXPECT().FindByTokenHash(gomock.Any(), f.token.Hash()).Return(f.req, nil)
	f.userRepo.EXPECT().FindByID(gomock.Any(), f.userID).Return(u, nil)
	f.userRepo.EXPECT().FindByIDForUpdate(inSSOTxMatcher{}, f.userID).Return(nil, user.ErrUserNotFound)

	_, err := f.execute(linkTestPassword)

	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		t.Errorf("expected ErrSSOLinkRequestNotFound, got %v", err)
	}
}

func captureSessionCreateSSO(
	repo *sessionmock.MockRepository,
	userID uuid.UUID,
	now time.Time,
) *session.TokenHash {
	var got session.TokenHash
	repo.EXPECT().
		Create(inSSOTxMatcher{}, userID, gomock.Any(), session.ExpiresAt(now), session.IssuedViaSSO).
		DoAndReturn(func(
			_ context.Context, uid uuid.UUID, h session.TokenHash, exp time.Time, via session.IssuedVia,
		) (session.Session, error) {
			got = h
			return session.New(uuid.New(), uid, exp, via)
		})
	return &got
}

// Another tab linked, cancelled or replaced the request while the password was
// being compared (SPEC-012: shown as expired). The identity and session mocks
// have no expectations, so creating either fails the test.
func TestLinkIdentityCommand_Execute_LinkRequestGoneInsideTx_ReturnsNotFoundError(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)

	f.expectPreTxLookups(t, u)
	f.userRepo.EXPECT().FindByIDForUpdate(inSSOTxMatcher{}, f.userID).Return(u, nil)
	f.linkRepo.EXPECT().FindByTokenHashForUpdate(inSSOTxMatcher{}, f.token.Hash()).
		Return(nil, ssolinkrequest.ErrSSOLinkRequestNotFound)

	out, err := f.execute(linkTestPassword)

	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) {
		t.Errorf("expected ErrSSOLinkRequestNotFound, got %v", err)
	}
	if out.Auth != nil || out.Provider != linkTestProvider {
		t.Errorf("output = %+v, want no auth and provider %q", out, linkTestProvider)
	}
}

// The request was valid before the transaction but has expired by the time
// its row is locked.
func TestLinkIdentityCommand_Execute_LinkRequestExpiredInsideTx_ReturnsExpiredError(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, 0, nil)
	expired, err := ssolinkrequest.Restore(ssolinkrequest.RestoreParams{
		TokenHash: f.token.Hash(),
		UserID:    f.userID,
		Provider:  linkTestProvider,
		Subject:   linkTestSubject,
		Email:     user.Email(linkTestEmail),
		ExpiresAt: linkNow,
		CreatedAt: linkNow.Add(-ssolinkrequest.ExpiryDuration),
	})
	if err != nil {
		t.Fatalf("Restore link request: %v", err)
	}

	f.expectPreTxLookups(t, u)
	f.userRepo.EXPECT().FindByIDForUpdate(inSSOTxMatcher{}, f.userID).Return(u, nil)
	f.linkRepo.EXPECT().FindByTokenHashForUpdate(inSSOTxMatcher{}, f.token.Hash()).Return(expired, nil)

	out, err := f.execute(linkTestPassword)

	if !errors.Is(err, ssolinkrequest.ErrSSOLinkRequestExpired) {
		t.Errorf("expected ErrSSOLinkRequestExpired, got %v", err)
	}
	if out.Auth != nil {
		t.Errorf("output auth = %+v, want nil", out.Auth)
	}
}

// A failed write of the counted failure rolls back the transaction, and the
// notification mock has no expectations, so a lock email is never requested.
func TestLinkIdentityCommand_Execute_RecordFailureUpdateFails_ReturnsErrorAndRollsBack(t *testing.T) {
	f := newLinkFixture(t)
	u := f.storedUser(t, user.MaxFailedLoginAttempts-1, nil)

	f.expectPreTxLookups(t, u)
	f.expectTxLocks(t, u)
	f.userRepo.EXPECT().Update(inSSOTxMatcher{}, gomock.Any()).Return(errLinkDBFail)

	_, err := f.execute("WrongPass1!")

	if !errors.Is(err, errLinkDBFail) {
		t.Fatalf("expected the storage error, got %v", err)
	}
	if errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("got ErrPasswordMismatch, want a 500-class error so the failure is not reported as counted")
	}
	if !errors.Is(f.tx.result, errLinkDBFail) {
		t.Errorf("tx returned %v, want the storage error so the transaction rolls back", f.tx.result)
	}
}
