package auth_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	changemock "github.com/Haya372/ai-trial/backend/domain/emailchangerequest/generated"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
	ratelimitmock "github.com/Haya372/ai-trial/backend/usecase/ratelimit/generated"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

const wantConfirmationURLPref = loginTestOrigin + "/email-change#token="

var errRedisDown = errors.New("redis down")

type emailChangeFixture struct {
	*loginFixture

	changes *changemock.MockRepository
	limiter *ratelimitmock.MockLimiter
	logs    *bytes.Buffer
	cmd     *authuc.RequestEmailChangeCommand
	user    user.User
	sess    session.Session
}

// newEmailChangeFixture signs in a user whose session was reauthenticated a
// minute before fixedNow. Its strict mocks fail on any call the test does not
// expect.
func newEmailChangeFixture(t *testing.T) *emailChangeFixture {
	t.Helper()
	f := newLoginFixture(t)
	ctrl := gomock.NewController(t)
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry() unexpected error: %v", err)
	}
	origin, err := authuc.NewWebAppOrigin(loginTestOrigin)
	if err != nil {
		t.Fatalf("NewWebAppOrigin() unexpected error: %v", err)
	}
	u := f.user(t, uuid.New(), userState{})
	sess := sessiontest.New(t, uuid.New(), u.ID(), session.ExpiresAt(fixedNow)).
		MarkReauthenticated(fixedNow.Add(-time.Minute))
	logs := &bytes.Buffer{}
	ef := &emailChangeFixture{
		loginFixture: f,
		changes:      changemock.NewMockRepository(ctrl),
		limiter:      ratelimitmock.NewMockLimiter(ctrl),
		logs:         logs,
		user:         u,
		sess:         sess,
	}
	ef.cmd = authuc.NewRequestEmailChangeCommand(
		f.users, f.sessions, ef.changes, f.notifs, ef.limiter, f.tx, testutil.FixedClock{Time: fixedNow}, registry, origin,
		slog.New(slog.NewJSONHandler(logs, nil)),
	)
	return ef
}

func (f *emailChangeFixture) execute(newEmail string) (authuc.RequestEmailChangeOutput, error) {
	return f.cmd.Execute(context.Background(), authuc.RequestEmailChangeInput{
		User: f.user, Session: f.sess, NewEmail: newEmail,
	})
}

func (f *emailChangeFixture) key() string { return f.user.ID().String() }

func (f *emailChangeFixture) expectLockAndCheck(decision ratelimit.Decision, checkErr error) {
	gomock.InOrder(
		f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil),
		f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(true, nil),
		f.limiter.EXPECT().Check(gomock.Any(), authuc.EmailChangeRequestPolicy, f.key(), fixedNow).
			Return(decision, checkErr),
	)
}

func (f *emailChangeFixture) expectRecord(err error) {
	f.limiter.EXPECT().Record(gomock.Any(), authuc.EmailChangeRequestPolicy, f.key(), fixedNow).Return(err)
}

func mustEmail(t *testing.T, s string) user.Email {
	t.Helper()
	e, err := user.NewEmail(s)
	if err != nil {
		t.Fatalf("NewEmail(%q) unexpected error: %v", s, err)
	}
	return e
}

func TestEmailChangeRequestPolicy_IsFivePerHour(t *testing.T) {
	want := ratelimit.Policy{Name: "email_change_requests", Limit: 5, Window: time.Hour}
	if authuc.EmailChangeRequestPolicy != want {
		t.Errorf("EmailChangeRequestPolicy = %+v, want %+v", authuc.EmailChangeRequestPolicy, want)
	}
}

func TestRequestEmailChangeCommand_Execute_FreeAddress_IssuesLinkAndRequestsEmail(t *testing.T) {
	f := newEmailChangeFixture(t)
	newEmail := mustEmail(t, changeNewEmail)

	// Recording inside the transaction keeps the limit serialized by the row
	// lock, and deleting first keeps one unused link per account (SPEC-014).
	var stored emailchangerequest.EmailChangeRequest
	var sent emailnotification.EmailNotification
	f.expectLockAndCheck(ratelimit.Decision{Allowed: true}, nil)
	gomock.InOrder(
		f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil),
		f.users.EXPECT().FindAllByEmailIgnoringCase(inTxMatcher{}, newEmail).Return([]user.User{}, nil),
		f.changes.EXPECT().Create(inTxMatcher{}, gomock.Any()).
			DoAndReturn(func(_ context.Context, r emailchangerequest.EmailChangeRequest) error {
				stored = r
				return nil
			}),
		f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).
			DoAndReturn(func(_ context.Context, n emailnotification.EmailNotification) error {
				sent = n
				return nil
			}),
		f.limiter.EXPECT().Record(inTxMatcher{}, authuc.EmailChangeRequestPolicy, f.key(), fixedNow).Return(nil),
	)

	out, err := f.execute("  " + changeNewEmail + " ")
	if err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
	if out.Outcome != authuc.EmailChangeRequestSent {
		t.Errorf("Outcome = %q, want %q", out.Outcome, authuc.EmailChangeRequestSent)
	}
	if f.tx.calls != 1 || f.tx.result != nil {
		t.Errorf("RunInTx calls = %d, result = %v, want one committed transaction", f.tx.calls, f.tx.result)
	}

	if stored.UserID() != f.user.ID() {
		t.Errorf("request UserID() = %v, want %v", stored.UserID(), f.user.ID())
	}
	if stored.NewEmail() != newEmail {
		t.Errorf("request NewEmail() = %q, want the trimmed %q", stored.NewEmail(), newEmail)
	}
	if want := fixedNow.Add(emailchangerequest.ExpiryDuration); !stored.ExpiresAt().Equal(want) {
		t.Errorf("request ExpiresAt() = %v, want %v", stored.ExpiresAt(), want)
	}

	if sent.Kind() != emailnotification.EmailKindEmailChangeConfirmation {
		t.Errorf("Kind() = %q, want %q", sent.Kind(), emailnotification.EmailKindEmailChangeConfirmation)
	}
	if sent.UserID() != f.user.ID() {
		t.Errorf("UserID() = %v, want %v", sent.UserID(), f.user.ID())
	}
	if sent.Recipient().String() != changeNewEmail {
		t.Errorf("Recipient() = %q, want the new address %q", sent.Recipient(), changeNewEmail)
	}
	params := sent.TemplateParams().Values()
	url, ok := params[emailnotification.ParamConfirmationURL]
	if len(params) != 1 || !ok || !strings.HasPrefix(url, wantConfirmationURLPref) {
		t.Fatalf("TemplateParams() = %v, want only confirmationUrl starting with %q", params, wantConfirmationURLPref)
	}
	// The link must carry the plaintext whose hash is stored, so it can be redeemed.
	plain := emailchangerequest.NewToken(strings.TrimPrefix(url, wantConfirmationURLPref))
	if plain.Hash() != stored.TokenHash() {
		t.Error("the token in confirmationUrl does not hash to the stored token hash")
	}
}

// Another account using the address must not be told apart from a free one:
// nothing is issued or sent, but the old link is invalidated and the attempt
// counts just as for a free address (SPEC-014).
func TestRequestEmailChangeCommand_Execute_TakenByAnotherAccount_InvalidatesOldLinkWithoutIssuing(t *testing.T) {
	f := newEmailChangeFixture(t)
	other := f.loginFixture.user(t, uuid.New(), userState{})
	f.expectLockAndCheck(ratelimit.Decision{Allowed: true}, nil)
	gomock.InOrder(
		f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil),
		f.users.EXPECT().FindAllByEmailIgnoringCase(inTxMatcher{}, mustEmail(t, "NEW@example.com")).
			Return([]user.User{other}, nil),
	)
	f.expectRecord(nil)

	out, err := f.execute("NEW@example.com")
	if err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
	if out.Outcome != authuc.EmailChangeRequestSilentTaken {
		t.Errorf("Outcome = %q, want %q", out.Outcome, authuc.EmailChangeRequestSilentTaken)
	}
	if f.tx.calls != 1 || f.tx.result != nil {
		t.Errorf("RunInTx calls = %d, result = %v, want one committed transaction", f.tx.calls, f.tx.result)
	}
}

func TestRequestEmailChangeCommand_Execute_NotReauthenticated_ReturnsReauthRequired(t *testing.T) {
	tests := []struct {
		name     string
		sess     func(f *emailChangeFixture) session.Session
		newEmail string
	}{
		{caseNeverReauthenticated, func(f *emailChangeFixture) session.Session {
			return sessiontest.New(t, f.sess.ID(), f.user.ID(), session.ExpiresAt(fixedNow))
		}, changeNewEmail},
		{caseExpiredExactlyNow, func(f *emailChangeFixture) session.Session {
			return f.sess.MarkReauthenticated(fixedNow.Add(-session.ReauthenticationWindow))
		}, changeNewEmail},
		{"expired with malformed address", func(f *emailChangeFixture) session.Session {
			return f.sess.MarkReauthenticated(fixedNow.Add(-session.ReauthenticationWindow))
		}, "not-an-address"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newEmailChangeFixture(t)
			f.sess = tt.sess(f)

			if _, err := f.execute(tt.newEmail); !errors.Is(err, authuc.ErrReauthRequired) {
				t.Errorf("error = %v, want ErrReauthRequired", err)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
			}
		})
	}
}

func TestRequestEmailChangeCommand_Execute_ReauthenticatedJustInTime_IsAccepted(t *testing.T) {
	f := newEmailChangeFixture(t)
	f.sess = f.sess.MarkReauthenticated(fixedNow.Add(-session.ReauthenticationWindow + time.Nanosecond))
	f.expectLockAndCheck(ratelimit.Decision{Allowed: true}, nil)
	f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
	f.users.EXPECT().FindAllByEmailIgnoringCase(inTxMatcher{}, gomock.Any()).Return(nil, nil)
	f.changes.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(nil)
	f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(nil)
	f.expectRecord(nil)

	if _, err := f.execute(changeNewEmail); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// Rejected input is not counted toward the limit: no link is issued and no
// email goes anywhere (SPEC-014).
func TestRequestEmailChangeCommand_Execute_InvalidInput_ReturnsValidationErrorWithoutCounting(t *testing.T) {
	tests := []struct {
		name     string
		newEmail string
		wantCode string
	}{
		{"malformed", "not-an-address", user.CodeInvalidEmailFormat},
		{"empty", "", user.CodeInvalidEmailFormat},
		{"same as current", loginTestEmail, authuc.CodeSameAsCurrentEmail},
		{"same as current ignoring case and spaces", " U@EX.com ", authuc.CodeSameAsCurrentEmail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newEmailChangeFixture(t)

			_, err := f.execute(tt.newEmail)
			var ve *domain.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("error = %v, want *domain.ValidationError", err)
			}
			if len(ve.Details) != 1 || ve.Details[0].Field != "newEmail" || ve.Details[0].Code != tt.wantCode {
				t.Errorf("Details = %+v, want one on newEmail with code %s", ve.Details, tt.wantCode)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx called %d times, want 0", f.tx.calls)
			}
		})
	}
}

func TestRequestEmailChangeCommand_Execute_LimitReached_ReturnsLimitExceededAndRollsBack(t *testing.T) {
	f := newEmailChangeFixture(t)
	f.expectLockAndCheck(ratelimit.Decision{Allowed: false, RetryAfter: 42 * time.Minute}, nil)

	_, err := f.execute(changeNewEmail)
	var le *ratelimit.LimitExceededError
	if !errors.As(err, &le) {
		t.Fatalf("error = %v, want *ratelimit.LimitExceededError", err)
	}
	if le.RetryAfter != 42*time.Minute {
		t.Errorf("RetryAfter = %v, want %v", le.RetryAfter, 42*time.Minute)
	}
	if f.tx.result == nil {
		t.Error("transaction committed, want it rolled back")
	}
}

func TestRequestEmailChangeCommand_Execute_CheckFails_ReturnsErrorAndRollsBack(t *testing.T) {
	f := newEmailChangeFixture(t)
	f.expectLockAndCheck(ratelimit.Decision{}, errRedisDown)

	_, err := f.execute(changeNewEmail)
	if !errors.Is(err, errRedisDown) {
		t.Errorf("error = %v, want it to wrap %v", err, errRedisDown)
	}
	if _, ok := errors.AsType[*ratelimit.LimitExceededError](err); ok {
		t.Error("a limiter failure must not be reported as the limit being reached")
	}
	if f.tx.result == nil {
		t.Error("transaction committed, want it rolled back")
	}
}

// A failed Record must not fail the request (ADR-045).
func TestRequestEmailChangeCommand_Execute_RecordFails_SucceedsAndLogsWithoutAddress(t *testing.T) {
	f := newEmailChangeFixture(t)
	f.expectLockAndCheck(ratelimit.Decision{Allowed: true}, nil)
	f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
	f.users.EXPECT().FindAllByEmailIgnoringCase(inTxMatcher{}, gomock.Any()).Return(nil, nil)
	f.changes.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(nil)
	f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(nil)
	f.expectRecord(errRedisDown)

	out, err := f.execute(changeNewEmail)
	if err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
	if out.Outcome != authuc.EmailChangeRequestSent {
		t.Errorf("Outcome = %q, want %q", out.Outcome, authuc.EmailChangeRequestSent)
	}
	if f.tx.result != nil {
		t.Errorf("transaction rolled back with %v, want it committed", f.tx.result)
	}
	logs := f.logs.String()
	if !strings.Contains(logs, `"level":"ERROR"`) || !strings.Contains(logs, errRedisDown.Error()) {
		t.Errorf("logs = %s, want an ERROR with the Record failure", logs)
	}
	if !strings.Contains(logs, f.user.ID().String()) {
		t.Errorf("logs = %s, want the user ID", logs)
	}
	if strings.Contains(logs, changeNewEmail) {
		t.Errorf("logs = %s, must not contain the new address", logs)
	}
}

// A failure before Record rolls the transaction back without recording, so a
// failed attempt does not use up the limit.
func TestRequestEmailChangeCommand_Execute_RepositoryErrors_RollBackWithoutRecording(t *testing.T) {
	tests := []struct {
		name   string
		expect func(f *emailChangeFixture)
		want   error
	}{
		{caseUserDeletedBeforeLock, func(f *emailChangeFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, user.ErrUserNotFound)
		}, user.ErrUserNotFound},
		{caseRowLockFails, func(f *emailChangeFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(nil, errDBFailure)
		}, errDBFailure},
		{caseCheckingSessionFails, func(f *emailChangeFixture) {
			f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
			f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(false, errDBFailure)
		}, errDBFailure},
		{"registration lookup fails", func(f *emailChangeFixture) {
			f.expectLockAndCheck(ratelimit.Decision{Allowed: true}, nil)
			f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
			f.users.EXPECT().FindAllByEmailIgnoringCase(inTxMatcher{}, gomock.Any()).Return(nil, errDBFailure)
		}, errDBFailure},
		{"deleting the old link fails", func(f *emailChangeFixture) {
			f.expectLockAndCheck(ratelimit.Decision{Allowed: true}, nil)
			f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{"storing the link fails", func(f *emailChangeFixture) {
			f.expectLockAndCheck(ratelimit.Decision{Allowed: true}, nil)
			f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
			f.users.EXPECT().FindAllByEmailIgnoringCase(inTxMatcher{}, gomock.Any()).Return(nil, nil)
			f.changes.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
		{caseRequestingEmailFails, func(f *emailChangeFixture) {
			f.expectLockAndCheck(ratelimit.Decision{Allowed: true}, nil)
			f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
			f.users.EXPECT().FindAllByEmailIgnoringCase(inTxMatcher{}, gomock.Any()).Return(nil, nil)
			f.changes.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(nil)
			f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(errDBFailure)
		}, errDBFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newEmailChangeFixture(t)
			tt.expect(f)

			if _, err := f.execute(changeNewEmail); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want it to wrap %v", err, tt.want)
			}
			if f.tx.result == nil {
				t.Error("transaction committed, want it rolled back")
			}
		})
	}
}

// The account itself is not "another account": its own row can match when its
// address changed between RequireAuth's read and the row lock.
func TestRequestEmailChangeCommand_Execute_OnlyOwnAccountMatches_IssuesLink(t *testing.T) {
	f := newEmailChangeFixture(t)
	f.expectLockAndCheck(ratelimit.Decision{Allowed: true}, nil)
	f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, gomock.Any()).Return(nil)
	f.users.EXPECT().FindAllByEmailIgnoringCase(inTxMatcher{}, gomock.Any()).Return([]user.User{f.user}, nil)
	f.changes.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(nil)
	f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).Return(nil)
	f.expectRecord(nil)

	out, err := f.execute(changeNewEmail)
	if err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
	if out.Outcome != authuc.EmailChangeRequestSent {
		t.Errorf("Outcome = %q, want %q", out.Outcome, authuc.EmailChangeRequestSent)
	}
}

// A concurrent password change that committed first deleted this session and
// the unused links under the lock; issuing a link now would let a signed-out
// session take the address (SPEC-014). The strict limiter mock fails on Check
// and Record.
func TestRequestEmailChangeCommand_Execute_SessionDeletedBeforeLock_ReturnsSessionNotFound(t *testing.T) {
	f := newEmailChangeFixture(t)
	f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil)
	f.sessions.EXPECT().ExistsByID(inTxMatcher{}, f.sess.ID()).Return(false, nil)

	if _, err := f.execute(changeNewEmail); !errors.Is(err, session.ErrSessionNotFound) {
		t.Errorf("error = %v, want ErrSessionNotFound", err)
	}
	if f.tx.result == nil {
		t.Error("transaction committed, want it rolled back")
	}
}
