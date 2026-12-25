package auth_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	notificationmock "github.com/Haya372/ai-trial/backend/domain/emailnotification/generated"
	"github.com/Haya372/ai-trial/backend/domain/session"
	sessionmock "github.com/Haya372/ai-trial/backend/domain/session/generated"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	challengemock "github.com/Haya372/ai-trial/backend/domain/twofactorchallenge/generated"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	credentialmock "github.com/Haya372/ai-trial/backend/domain/twofactorcredential/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

var fixedNow = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

const (
	loginTestEmail       = "u@ex.com"
	loginTestOrigin      = "http://localhost:5173"
	wrongPassword        = "WrongPass1!"
	wantResetRequestURL  = loginTestOrigin + "/password-reset/request"
	sessionLifetimeInDay = 30
)

var hashOf = sync.OnceValues(func() (map[string]string, error) {
	hashes := map[string]string{}
	for _, plain := range []string{testPassword, wrongPassword} {
		p, err := user.NewPassword(plain)
		if err != nil {
			return nil, err
		}
		hashes[plain] = p.Hash()
	}
	return hashes, nil
})

type txKey struct{}

// recordingTx marks the context it hands to fn, so a matcher can tell
// whether a repository call ran inside the transaction, and keeps fn's
// result to show whether the transaction would commit.
type recordingTx struct {
	calls  int
	result error
}

func (r *recordingTx) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	r.calls++
	r.result = fn(context.WithValue(ctx, txKey{}, true))
	return r.result
}

type inTxMatcher struct{}

func (inTxMatcher) Matches(x any) bool {
	ctx, ok := x.(context.Context)
	return ok && ctx.Value(txKey{}) == true
}

func (inTxMatcher) String() string { return "context inside the transaction" }

type loginFixture struct {
	users       *usermock.MockRepository
	sessions    *sessionmock.MockRepository
	notifs      *notificationmock.MockRepository
	credentials *credentialmock.MockRepository
	challenges  *challengemock.MockRepository
	tx          *recordingTx
	cmd         *authuc.LoginCommand
	email       user.Email
}

func newLoginFixture(t *testing.T) *loginFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry() unexpected error: %v", err)
	}
	origin, err := authuc.NewWebAppOrigin(loginTestOrigin)
	if err != nil {
		t.Fatalf("NewWebAppOrigin() unexpected error: %v", err)
	}
	email, err := user.NewEmail(loginTestEmail)
	if err != nil {
		t.Fatalf("NewEmail() unexpected error: %v", err)
	}
	f := &loginFixture{
		users:       usermock.NewMockRepository(ctrl),
		sessions:    sessionmock.NewMockRepository(ctrl),
		notifs:      notificationmock.NewMockRepository(ctrl),
		credentials: credentialmock.NewMockRepository(ctrl),
		challenges:  challengemock.NewMockRepository(ctrl),
		tx:          &recordingTx{},
		email:       email,
	}
	f.cmd = authuc.NewLoginCommand(authuc.LoginDeps{
		Users: f.users, Sessions: f.sessions, Notifications: f.notifs,
		Credentials: f.credentials, Challenges: f.challenges,
		Tx: f.tx, Clock: testutil.FixedClock{Time: fixedNow}, Templates: registry, Origin: origin,
	})
	return f
}

type userState struct {
	password    string
	failedCount int
	lockedUntil *time.Time
}

func (f *loginFixture) user(t *testing.T, id uuid.UUID, s userState) user.User {
	t.Helper()
	hashes, err := hashOf()
	if err != nil {
		t.Fatalf("hash passwords: %v", err)
	}
	if s.password == "" {
		s.password = testPassword
	}
	u, err := user.Restore(user.RestoreParams{
		ID: id, Email: f.email, DisplayName: "U", PasswordHash: hashes[s.password],
		FailedLoginCount: s.failedCount, LockedUntil: s.lockedUntil,
	})
	if err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	return u
}

// expectStored makes FindByEmail and FindByIDForUpdate return the same user.
func (f *loginFixture) expectStored(t *testing.T, s userState) user.User {
	t.Helper()
	u := f.user(t, uuid.New(), s)
	f.users.EXPECT().FindByEmail(gomock.Any(), f.email).Return(u, nil)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
	return u
}

// expectTwoFactorDisabled makes the credential lookup inside the transaction
// find no two-factor authentication for the user.
func (f *loginFixture) expectTwoFactorDisabled(userID uuid.UUID) {
	f.credentials.EXPECT().FindByUserID(inTxMatcher{}, userID).
		Return(nil, twofactorcredential.ErrTwoFactorNotEnabled)
}

// expectTwoFactorEnabled makes the credential lookup find one; the login
// only checks that it exists.
func (f *loginFixture) expectTwoFactorEnabled(userID uuid.UUID) {
	f.credentials.EXPECT().FindByUserID(inTxMatcher{}, userID).Return(nil, nil)
}

func (f *loginFixture) captureChallengeCreate() *twofactorchallenge.TwoFactorChallenge {
	var got twofactorchallenge.TwoFactorChallenge
	f.challenges.EXPECT().Create(inTxMatcher{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, c twofactorchallenge.TwoFactorChallenge) error {
			got = c
			return nil
		})
	return &got
}

func (f *loginFixture) captureUpdate() *user.User {
	var got user.User
	f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).DoAndReturn(func(_ context.Context, u user.User) error {
		got = u
		return nil
	})
	return &got
}

func (f *loginFixture) captureNotification() *emailnotification.EmailNotification {
	var got emailnotification.EmailNotification
	f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, n emailnotification.EmailNotification) error {
			got = n
			return nil
		})
	return &got
}

func (f *loginFixture) captureSessionCreate(userID uuid.UUID) *session.TokenHash {
	return captureSessionCreateMatching(f.sessions, inTxMatcher{}, userID, fixedNow.Add(sessionLifetimeInDay*24*time.Hour))
}

// captureSessionCreate expects one session Create call and records the token
// hash it receives, so tests can assert it matches the token returned to the caller.
func captureSessionCreate(
	repo *sessionmock.MockRepository, userID uuid.UUID, expiresAt time.Time,
) *session.TokenHash {
	return captureSessionCreateMatching(repo, gomock.Any(), userID, expiresAt)
}

func captureSessionCreateMatching(
	repo *sessionmock.MockRepository, ctx gomock.Matcher, userID uuid.UUID, expiresAt time.Time,
) *session.TokenHash {
	var got session.TokenHash
	repo.EXPECT().
		Create(ctx, userID, gomock.Any(), expiresAt, session.IssuedViaPassword).
		DoAndReturn(func(
			_ context.Context, uid uuid.UUID, h session.TokenHash, exp time.Time, via session.IssuedVia,
		) (session.Session, error) {
			got = h
			return session.New(uuid.New(), uid, exp, via)
		})
	return &got
}

func (f *loginFixture) login(password string) (*authuc.LoginOutput, error) {
	return f.cmd.Execute(context.Background(), authuc.LoginInput{Email: loginTestEmail, Password: password})
}

func TestLoginCommand_Execute_ValidCredentials_ReturnsAuthOutput(t *testing.T) {
	f := newLoginFixture(t)
	u := f.expectStored(t, userState{})
	f.expectTwoFactorDisabled(u.ID())
	storedHash := f.captureSessionCreate(u.ID())

	out, err := f.login(testPassword)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != authuc.LoginStatusLoggedIn {
		t.Errorf("Status = %q, want %q", out.Status, authuc.LoginStatusLoggedIn)
	}
	if out.TwoFactorEnabled {
		t.Error("TwoFactorEnabled = true, want false")
	}
	if out.User.ID() != u.ID() {
		t.Errorf("User.ID() = %v, want %v", out.User.ID(), u.ID())
	}
	if out.SessionToken.String() == "" {
		t.Fatal("expected a plaintext session token in the output")
	}
	if storedHash.String() != out.SessionToken.Hash().String() {
		t.Errorf("repository received hash %q, want hash of the returned token %q",
			storedHash.String(), out.SessionToken.Hash().String())
	}
	if storedHash.String() == out.SessionToken.String() {
		t.Error("repository must not receive the plaintext token")
	}
}

func TestLoginCommand_Execute_ValidCredentials_ClearsLoginFailures(t *testing.T) {
	tests := []struct {
		name  string
		state userState
	}{
		{caseFailuresCounted, userState{failedCount: 4}},
		{"lock expired before now", userState{lockedUntil: new(fixedNow.Add(-time.Minute))}},
		{"lock expires exactly now", userState{failedCount: 1, lockedUntil: new(fixedNow)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLoginFixture(t)
			u := f.expectStored(t, tt.state)
			f.expectTwoFactorDisabled(u.ID())
			updated := f.captureUpdate()
			f.captureSessionCreate(u.ID())

			if _, err := f.login(testPassword); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if (*updated).FailedLoginCount() != 0 {
				t.Errorf("FailedLoginCount() = %d, want 0", (*updated).FailedLoginCount())
			}
			if (*updated).LockedUntil() != nil {
				t.Errorf("LockedUntil() = %v, want nil", (*updated).LockedUntil())
			}
		})
	}
}

func TestLoginCommand_Execute_WrongPassword_CountsFailureAndCommits(t *testing.T) {
	f := newLoginFixture(t)
	f.expectStored(t, userState{failedCount: 1})
	updated := f.captureUpdate()

	_, err := f.login(wrongPassword)
	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("expected ErrPasswordMismatch, got %v", err)
	}
	if (*updated).FailedLoginCount() != 2 {
		t.Errorf("FailedLoginCount() = %d, want 2", (*updated).FailedLoginCount())
	}
	if (*updated).LockedUntil() != nil {
		t.Errorf("LockedUntil() = %v, want nil", (*updated).LockedUntil())
	}
	if f.tx.result != nil {
		t.Errorf("transaction returned %v, want nil so the failure count commits", f.tx.result)
	}
}

func TestLoginCommand_Execute_FifthWrongPassword_LocksAndRequestsEmail(t *testing.T) {
	f := newLoginFixture(t)
	u := f.expectStored(t, userState{failedCount: 4})
	updated := f.captureUpdate()
	notification := f.captureNotification()

	_, err := f.login(wrongPassword)
	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("expected ErrPasswordMismatch, got %v", err)
	}
	if f.tx.result != nil {
		t.Errorf("transaction returned %v, want nil so the lock commits", f.tx.result)
	}
	if (*updated).FailedLoginCount() != 0 {
		t.Errorf("FailedLoginCount() = %d, want 0", (*updated).FailedLoginCount())
	}
	wantLockedUntil := fixedNow.Add(15 * time.Minute)
	if got := (*updated).LockedUntil(); got == nil || !got.Equal(wantLockedUntil) {
		t.Errorf("LockedUntil() = %v, want %v", got, wantLockedUntil)
	}
	n := *notification
	if n.Kind() != emailnotification.EmailKindAccountLocked {
		t.Errorf("Kind() = %q, want %q", n.Kind(), emailnotification.EmailKindAccountLocked)
	}
	if n.UserID() != u.ID() {
		t.Errorf("UserID() = %v, want %v", n.UserID(), u.ID())
	}
	if n.Recipient().String() != loginTestEmail {
		t.Errorf("Recipient() = %q, want %q", n.Recipient(), loginTestEmail)
	}
	if n.Status() != emailnotification.StatusPending {
		t.Errorf("Status() = %q, want %q", n.Status(), emailnotification.StatusPending)
	}
	if !n.RequestedAt().Equal(fixedNow) {
		t.Errorf("RequestedAt() = %v, want %v", n.RequestedAt(), fixedNow)
	}
	params := n.TemplateParams().Values()
	if len(params) != 1 || params["resetRequestUrl"] != wantResetRequestURL {
		t.Errorf("TemplateParams() = %v, want only resetRequestUrl=%q", params, wantResetRequestURL)
	}
}

// The cases below must reject the login without touching the stored user,
// the notifications or the sessions; the strict mocks fail on any such call.
func TestLoginCommand_Execute_RejectedWithoutChanges(t *testing.T) {
	lockedUntil := new(fixedNow.Add(time.Second))
	tests := []struct {
		name     string
		state    userState
		password string
	}{
		{"locked, correct password", userState{lockedUntil: lockedUntil}, testPassword},
		{"locked, wrong password", userState{failedCount: 2, lockedUntil: lockedUntil}, wrongPassword},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLoginFixture(t)
			f.expectStored(t, tt.state)

			if _, err := f.login(tt.password); !errors.Is(err, user.ErrPasswordMismatch) {
				t.Errorf("expected ErrPasswordMismatch, got %v", err)
			}
		})
	}
}

// A password reset that commits between the bcrypt comparison and the row
// lock must not let the old password open a session.
func TestLoginCommand_Execute_PasswordChangedDuringComparison_Rejects(t *testing.T) {
	f := newLoginFixture(t)
	id := uuid.New()
	f.users.EXPECT().FindByEmail(gomock.Any(), f.email).Return(f.user(t, id, userState{}), nil)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, id).
		Return(f.user(t, id, userState{password: wrongPassword}), nil)

	if _, err := f.login(testPassword); !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
}

func TestLoginCommand_Execute_UserDeletedBeforeRowLock_Rejects(t *testing.T) {
	for _, password := range []string{testPassword, wrongPassword} {
		t.Run(password, func(t *testing.T) {
			f := newLoginFixture(t)
			u := f.user(t, uuid.New(), userState{})
			f.users.EXPECT().FindByEmail(gomock.Any(), f.email).Return(u, nil)
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(nil, user.ErrUserNotFound)

			if _, err := f.login(password); !errors.Is(err, user.ErrPasswordMismatch) {
				t.Errorf("expected ErrPasswordMismatch, got %v", err)
			}
			if f.tx.result != nil {
				t.Errorf("transaction returned %v, want nil", f.tx.result)
			}
		})
	}
}

func TestLoginCommand_Execute_UnknownEmail_ReturnsUserNotFound(t *testing.T) {
	f := newLoginFixture(t)
	f.users.EXPECT().FindByEmail(gomock.Any(), f.email).Return(nil, user.ErrUserNotFound)

	if _, err := f.login(testPassword); !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0 so unknown emails are not counted", f.tx.calls)
	}
}

const malformedPassword = "short"

func TestLoginCommand_Execute_UnknownEmail_MalformedPassword_ReturnsUserNotFound(t *testing.T) {
	f := newLoginFixture(t)
	f.users.EXPECT().FindByEmail(gomock.Any(), f.email).Return(nil, user.ErrUserNotFound)

	if _, err := f.login(malformedPassword); !errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx called %d times, want 0 so unknown emails are not counted", f.tx.calls)
	}
}

// SPEC-011 treats a malformed password as a wrong one, so it counts toward
// the lock like any other failure.
func TestLoginCommand_Execute_KnownEmail_MalformedPassword_CountsFailure(t *testing.T) {
	f := newLoginFixture(t)
	f.expectStored(t, userState{failedCount: 1})
	updated := f.captureUpdate()

	if _, err := f.login(malformedPassword); !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("expected ErrPasswordMismatch, got %v", err)
	}
	if (*updated).FailedLoginCount() != 2 {
		t.Errorf("FailedLoginCount() = %d, want 2", (*updated).FailedLoginCount())
	}
}

func TestLoginCommand_Execute_KnownEmail_FifthMalformedPassword_Locks(t *testing.T) {
	f := newLoginFixture(t)
	f.expectStored(t, userState{failedCount: 4})
	updated := f.captureUpdate()
	notification := f.captureNotification()

	if _, err := f.login(malformedPassword); !errors.Is(err, user.ErrPasswordMismatch) {
		t.Fatalf("expected ErrPasswordMismatch, got %v", err)
	}
	if (*updated).LockedUntil() == nil {
		t.Error("LockedUntil() = nil, want the account locked")
	}
	if *notification == nil || (*notification).Kind() != emailnotification.EmailKindAccountLocked {
		t.Errorf("notification = %v, want an account_locked email", *notification)
	}
}

func TestLoginCommand_Execute_LockedAccount_MalformedPassword_RejectsWithoutChanges(t *testing.T) {
	f := newLoginFixture(t)
	f.expectStored(t, userState{failedCount: 2, lockedUntil: new(fixedNow.Add(time.Second))})

	if _, err := f.login(malformedPassword); !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
}

// minBcryptDuration is far below the cost of one bcrypt comparison at cost 10
// (tens of milliseconds) and far above a login that skips it (microseconds).
const minBcryptDuration = 5 * time.Millisecond

// An account created by SSO has no password (SPEC-012). Its login must pay
// the same bcrypt cost as any other rejection, return the same error as a
// wrong password, and neither lock nor update the users row; the strict mocks
// fail on FindByIDForUpdate or Update.
func TestLoginCommand_Execute_PasswordlessAccount_RejectsAfterDummyComparisonWithoutChanges(t *testing.T) {
	for _, password := range []string{testPassword, malformedPassword} {
		t.Run(password, func(t *testing.T) {
			f := newLoginFixture(t)
			u, err := user.Restore(user.RestoreParams{
				ID: uuid.New(), Email: f.email, DisplayName: "U", FailedLoginCount: 2,
			})
			if err != nil {
				t.Fatalf("Restore() unexpected error: %v", err)
			}
			f.users.EXPECT().FindByEmail(gomock.Any(), f.email).Return(u, nil)

			start := time.Now()
			_, err = f.login(password)
			elapsed := time.Since(start)

			if !errors.Is(err, user.ErrPasswordMismatch) {
				t.Errorf("expected ErrPasswordMismatch, got %v", err)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx called %d times, want 0 so the users row is not locked", f.tx.calls)
			}
			if elapsed < minBcryptDuration {
				t.Errorf("login took %v, want at least %v so a bcrypt comparison ran", elapsed, minBcryptDuration)
			}
		})
	}
}

func TestLoginCommand_Execute_InvalidEmailFormat_ReturnsEmailValidationError(t *testing.T) {
	f := newLoginFixture(t)
	// "a@b" passes the OpenAPI email format (net/mail) but fails user.NewEmail.
	_, err := f.cmd.Execute(context.Background(), authuc.LoginInput{Email: "a@b", Password: testPassword})
	ve, ok := errors.AsType[*domain.ValidationError](err)
	if !ok {
		t.Fatalf("expected *ValidationError, got %T: %v", err, err)
	}
	if len(ve.Details) != 1 || ve.Details[0].Field != "email" || ve.Details[0].Code != user.CodeInvalidEmailFormat {
		t.Errorf("expected email INVALID_FORMAT detail, got %+v", ve.Details)
	}
}

func TestLoginCommand_Execute_FindByEmailFails_ReturnsError(t *testing.T) {
	f := newLoginFixture(t)
	f.users.EXPECT().FindByEmail(gomock.Any(), f.email).Return(nil, errDBFailure)

	if _, err := f.login(testPassword); !errors.Is(err, errDBFailure) {
		t.Errorf("expected errDBFailure, got %v", err)
	}
}

func TestLoginCommand_Execute_StorageFailsInTransaction_ReturnsError(t *testing.T) {
	tests := []struct {
		name     string
		password string
		setup    func(f *loginFixture, u user.User)
	}{
		{"row lock", testPassword, func(f *loginFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(nil, errDBFailure)
		}},
		{"update failures", wrongPassword, func(f *loginFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}},
		{"create notification", wrongPassword, func(f *loginFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}},
		{"find credential", testPassword, func(f *loginFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
			f.credentials.EXPECT().FindByUserID(inTxMatcher{}, u.ID()).Return(nil, errDBFailure)
		}},
		{"create challenge", testPassword, func(f *loginFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
			f.expectTwoFactorEnabled(u.ID())
			f.challenges.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}},
		{"create session", testPassword, func(f *loginFixture, u user.User) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, u.ID()).Return(u, nil)
			f.expectTwoFactorDisabled(u.ID())
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil)
			f.sessions.EXPECT().Create(inTxMatcher{}, u.ID(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errDBFailure)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLoginFixture(t)
			u := f.user(t, uuid.New(), userState{failedCount: 4})
			f.users.EXPECT().FindByEmail(gomock.Any(), f.email).Return(u, nil)
			tt.setup(f, u)

			_, err := f.login(tt.password)
			if !errors.Is(err, errDBFailure) {
				t.Errorf("expected errDBFailure, got %v", err)
			}
			if !errors.Is(f.tx.result, errDBFailure) {
				t.Errorf("transaction returned %v, want errDBFailure so it rolls back", f.tx.result)
			}
		})
	}
}

// With two-factor authentication enabled, a matching password only starts
// the second step: no session, and the counted failures stay until the
// second step succeeds (SPEC-016).
func TestLoginCommand_Execute_TwoFactorEnabled_IssuesChallengeWithoutSession(t *testing.T) {
	tests := []struct {
		name  string
		state userState
	}{
		{"no failures counted", userState{}},
		{caseFailuresCounted, userState{failedCount: 4}},
		{"lock expired before now", userState{lockedUntil: new(fixedNow.Add(-time.Minute))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLoginFixture(t)
			u := f.expectStored(t, tt.state)
			f.expectTwoFactorEnabled(u.ID())
			stored := f.captureChallengeCreate()

			out, err := f.login(testPassword)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if out.Status != authuc.LoginStatusTwoFactorRequired {
				t.Errorf("Status = %q, want %q", out.Status, authuc.LoginStatusTwoFactorRequired)
			}
			if !out.TwoFactorEnabled {
				t.Error("TwoFactorEnabled = false, want true")
			}
			if out.SessionToken.String() != "" {
				t.Error("expected no session token in the output")
			}
			c := *stored
			if c.UserID() != u.ID() {
				t.Errorf("challenge UserID() = %v, want %v", c.UserID(), u.ID())
			}
			if want := fixedNow.Add(twofactorchallenge.ExpiryDuration); !c.ExpiresAt().Equal(want) {
				t.Errorf("challenge ExpiresAt() = %v, want %v", c.ExpiresAt(), want)
			}
			if out.ChallengeToken.String() == "" {
				t.Fatal("expected a plaintext challenge token in the output")
			}
			if c.TokenHash() != out.ChallengeToken.Hash() {
				t.Errorf("repository received hash %q, want hash of the returned token %q",
					c.TokenHash().String(), out.ChallengeToken.Hash().String())
			}
			if f.tx.result != nil {
				t.Errorf("transaction returned %v, want nil so it commits", f.tx.result)
			}
		})
	}
}

// A wrong password or a locked account answers the same error whether or not
// two-factor authentication is enabled, so the credential is never looked up
// (SPEC-016).
func TestLoginCommand_Execute_RejectedLogin_DoesNotLookUpTwoFactor(t *testing.T) {
	tests := []struct {
		name     string
		state    userState
		password string
	}{
		{"locked, correct password", userState{lockedUntil: new(fixedNow.Add(time.Second))}, testPassword},
		{"wrong password", userState{}, wrongPassword},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLoginFixture(t)
			f.expectStored(t, tt.state)
			f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).Return(nil).AnyTimes()

			if _, err := f.login(tt.password); !errors.Is(err, user.ErrPasswordMismatch) {
				t.Errorf("expected ErrPasswordMismatch, got %v", err)
			}
		})
	}
}
