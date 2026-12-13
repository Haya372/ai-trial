package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	changemock "github.com/Haya372/ai-trial/backend/domain/emailchangerequest/generated"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	notificationmock "github.com/Haya372/ai-trial/backend/domain/emailnotification/generated"
	tokenmock "github.com/Haya372/ai-trial/backend/domain/passwordresettoken/generated"
	linkmock "github.com/Haya372/ai-trial/backend/domain/ssolinkrequest/generated"
	"github.com/Haya372/ai-trial/backend/domain/user"
	usermock "github.com/Haya372/ai-trial/backend/domain/user/generated"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

const (
	changePlainToken = "plain-change-token"
	changeNewEmail   = "new@example.com"
)

// confirmNow crosses midnight in JST, so the changedAt assertion fails if the
// time is formatted in UTC.
var confirmNow = time.Date(2024, 1, 1, 15, 4, 5, 0, time.UTC)

const wantChangedAt = "2024-01-02 00:04 JST"

type confirmEmailChangeFixture struct {
	users   *usermock.MockRepository
	changes *changemock.MockRepository
	tokens  *tokenmock.MockRepository
	links   *linkmock.MockRepository
	notifs  *notificationmock.MockRepository
	tx      *recordingTx
	cmd     *authuc.ConfirmEmailChangeCommand
	user    user.User
	hash    emailchangerequest.TokenHash
}

func newConfirmEmailChangeFixture(t *testing.T) *confirmEmailChangeFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry() unexpected error: %v", err)
	}
	u, err := user.Restore(user.RestoreParams{ID: uuid.New(), Email: testEmail, DisplayName: "U"})
	if err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	f := &confirmEmailChangeFixture{
		users:   usermock.NewMockRepository(ctrl),
		changes: changemock.NewMockRepository(ctrl),
		tokens:  tokenmock.NewMockRepository(ctrl),
		links:   linkmock.NewMockRepository(ctrl),
		notifs:  notificationmock.NewMockRepository(ctrl),
		tx:      &recordingTx{},
		user:    u,
		hash:    emailchangerequest.NewToken(changePlainToken).Hash(),
	}
	f.cmd = authuc.NewConfirmEmailChangeCommand(
		f.users, f.changes, f.tokens, f.links, f.notifs, f.tx, testutil.FixedClock{Time: confirmNow}, registry,
	)
	return f
}

func (f *confirmEmailChangeFixture) execute(token string) error {
	return f.cmd.Execute(context.Background(), authuc.ConfirmEmailChangeInput{Token: token})
}

// request returns the user's link to changeNewEmail issued issuedAgo before
// confirmNow.
func (f *confirmEmailChangeFixture) request(
	t *testing.T, issuedAgo time.Duration,
) emailchangerequest.EmailChangeRequest {
	t.Helper()
	created := confirmNow.Add(-issuedAgo)
	r, err := emailchangerequest.Restore(emailchangerequest.RestoreParams{
		ID: uuid.New(), UserID: f.user.ID(), TokenHash: f.hash, NewEmail: changeNewEmail,
		ExpiresAt: created.Add(emailchangerequest.ExpiryDuration), CreatedAt: created,
	})
	if err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	return r
}

// expectLocked expects the lookup and the locks up to the link row, in the
// order SPEC-014 fixes to avoid deadlocks.
func (f *confirmEmailChangeFixture) expectLocked(found, locked emailchangerequest.EmailChangeRequest) {
	f.changes.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(found, nil)
	gomock.InOrder(
		f.users.EXPECT().LockEmailIgnoringCase(inTxMatcher{}, user.Email(changeNewEmail)).Return(nil),
		f.users.EXPECT().FindByIDForUpdate(inTxMatcher{}, f.user.ID()).Return(f.user, nil),
		f.changes.EXPECT().FindByTokenHashForUpdate(inTxMatcher{}, f.hash).Return(locked, nil),
	)
}

func (f *confirmEmailChangeFixture) expectNoOtherOwner(owners ...user.User) {
	f.users.EXPECT().FindAllByEmailIgnoringCase(inTxMatcher{}, user.Email(changeNewEmail)).Return(owners, nil)
}

func TestConfirmEmailChangeCommand_Execute_ValidToken_ChangesEmailAndNotifiesPreviousAddress(t *testing.T) {
	f := newConfirmEmailChangeFixture(t)
	req := f.request(t, time.Hour)
	f.expectLocked(req, req)
	f.expectNoOtherOwner()

	var notification emailnotification.EmailNotification
	var saved user.User
	// The notification is requested before the address changes, so it goes to
	// the previous address (SPEC-014).
	gomock.InOrder(
		f.notifs.EXPECT().Create(inTxMatcher{}, gomock.Any()).
			DoAndReturn(func(_ context.Context, n emailnotification.EmailNotification) error {
				notification = n
				return nil
			}),
		f.users.EXPECT().Update(inTxMatcher{}, gomock.Any()).DoAndReturn(func(_ context.Context, u user.User) error {
			saved = u
			return nil
		}),
	)
	f.changes.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)
	f.tokens.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)
	f.links.EXPECT().DeleteByUserID(inTxMatcher{}, f.user.ID()).Return(nil)

	if err := f.execute(changePlainToken); err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
	if f.tx.calls != 1 {
		t.Errorf("RunInTx calls = %d, want 1", f.tx.calls)
	}
	if saved.Email() != changeNewEmail {
		t.Errorf("saved Email() = %q, want %q", saved.Email(), changeNewEmail)
	}
	if notification.Kind() != emailnotification.EmailKindEmailChangeNotification {
		t.Errorf("Kind() = %q, want %q", notification.Kind(), emailnotification.EmailKindEmailChangeNotification)
	}
	if notification.Recipient().String() != testEmail {
		t.Errorf("Recipient() = %q, want the previous address %q", notification.Recipient(), testEmail)
	}
	if got := notification.TemplateParams().Values()[emailnotification.ParamChangedAt]; got != wantChangedAt {
		t.Errorf("changedAt = %q, want %q", got, wantChangedAt)
	}
}

// The user's own row matches when the new address differs from the current
// one only in case.
func TestConfirmEmailChangeCommand_Execute_OnlyOwnAccountMatches_ChangesEmail(t *testing.T) {
	f := newConfirmEmailChangeFixture(t)
	req := f.request(t, time.Hour)
	f.expectLocked(req, req)
	f.expectNoOtherOwner(f.user)
	f.notifs.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)
	f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil)
	f.changes.EXPECT().DeleteByUserID(gomock.Any(), f.user.ID()).Return(nil)
	f.tokens.EXPECT().DeleteByUserID(gomock.Any(), f.user.ID()).Return(nil)
	f.links.EXPECT().DeleteByUserID(gomock.Any(), f.user.ID()).Return(nil)

	if err := f.execute(changePlainToken); err != nil {
		t.Fatalf("Execute() unexpected error: %v", err)
	}
}

func TestConfirmEmailChangeCommand_Execute_EmptyToken_ReturnsValidationError(t *testing.T) {
	f := newConfirmEmailChangeFixture(t)

	var ve *domain.ValidationError
	if err := f.execute(""); !errors.As(err, &ve) {
		t.Fatalf("error = %v, want *domain.ValidationError", err)
	}
	if f.tx.calls != 0 {
		t.Errorf("RunInTx calls = %d, want 0", f.tx.calls)
	}
}

func TestConfirmEmailChangeCommand_Execute_InvalidBeforeLock_ReturnsErrorWithoutTransaction(t *testing.T) {
	cases := []struct {
		name    string
		found   func(f *confirmEmailChangeFixture) (emailchangerequest.EmailChangeRequest, error)
		wantErr error
	}{
		{
			name: "unknown token",
			found: func(*confirmEmailChangeFixture) (emailchangerequest.EmailChangeRequest, error) {
				return nil, emailchangerequest.ErrEmailChangeRequestNotFound
			},
			wantErr: emailchangerequest.ErrEmailChangeRequestNotFound,
		},
		{
			// Exactly 24 hours after issue counts as expired (SPEC-014).
			name: "expired",
			found: func(f *confirmEmailChangeFixture) (emailchangerequest.EmailChangeRequest, error) {
				return f.request(t, emailchangerequest.ExpiryDuration), nil
			},
			wantErr: emailchangerequest.ErrEmailChangeRequestExpired,
		},
		{
			name: "lookup fails",
			found: func(*confirmEmailChangeFixture) (emailchangerequest.EmailChangeRequest, error) {
				return nil, errDBFailure
			},
			wantErr: errDBFailure,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newConfirmEmailChangeFixture(t)
			f.changes.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(tc.found(f))

			if err := f.execute(changePlainToken); !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if f.tx.calls != 0 {
				t.Errorf("RunInTx calls = %d, want 0", f.tx.calls)
			}
		})
	}
}

func TestConfirmEmailChangeCommand_Execute_UserDeleted_ReturnsNotFound(t *testing.T) {
	f := newConfirmEmailChangeFixture(t)
	f.changes.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(f.request(t, time.Hour), nil)
	f.users.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
	f.users.EXPECT().FindByIDForUpdate(gomock.Any(), f.user.ID()).Return(nil, user.ErrUserNotFound)

	err := f.execute(changePlainToken)
	if !errors.Is(err, emailchangerequest.ErrEmailChangeRequestNotFound) {
		t.Fatalf("error = %v, want ErrEmailChangeRequestNotFound", err)
	}
	if errors.Is(err, user.ErrUserNotFound) {
		t.Errorf("error = %v, must not report ErrUserNotFound, which handlers answer differently", err)
	}
}

func TestConfirmEmailChangeCommand_Execute_InvalidUnderLock_RollsBack(t *testing.T) {
	cases := []struct {
		name    string
		locked  func(f *confirmEmailChangeFixture) (emailchangerequest.EmailChangeRequest, error)
		wantErr error
	}{
		{
			// A newer request or a concurrent confirmation deleted the row.
			name: "row gone",
			locked: func(*confirmEmailChangeFixture) (emailchangerequest.EmailChangeRequest, error) {
				return nil, emailchangerequest.ErrEmailChangeRequestNotFound
			},
			wantErr: emailchangerequest.ErrEmailChangeRequestNotFound,
		},
		{
			name: "expired",
			locked: func(f *confirmEmailChangeFixture) (emailchangerequest.EmailChangeRequest, error) {
				return f.request(t, emailchangerequest.ExpiryDuration+time.Second), nil
			},
			wantErr: emailchangerequest.ErrEmailChangeRequestExpired,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newConfirmEmailChangeFixture(t)
			f.changes.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(f.request(t, time.Hour), nil)
			f.users.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
			f.users.EXPECT().FindByIDForUpdate(gomock.Any(), f.user.ID()).Return(f.user, nil)
			f.changes.EXPECT().FindByTokenHashForUpdate(gomock.Any(), f.hash).Return(tc.locked(f))

			if err := f.execute(changePlainToken); !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if f.tx.result == nil {
				t.Error("transaction returned nil, want an error so it rolls back")
			}
		})
	}
}

func TestConfirmEmailChangeCommand_Execute_TakenByAnotherAccount_DeletesLinkAndCommits(t *testing.T) {
	f := newConfirmEmailChangeFixture(t)
	req := f.request(t, time.Hour)
	f.expectLocked(req, req)
	other, err := user.Restore(user.RestoreParams{ID: uuid.New(), Email: "NEW@example.com", DisplayName: "O"})
	if err != nil {
		t.Fatalf("Restore() unexpected error: %v", err)
	}
	f.expectNoOtherOwner(other)
	f.changes.EXPECT().Delete(inTxMatcher{}, req.ID()).Return(nil)

	if err := f.execute(changePlainToken); !errors.Is(err, user.ErrEmailTaken) {
		t.Fatalf("error = %v, want ErrEmailTaken", err)
	}
	if f.tx.calls != 1 {
		t.Errorf("RunInTx calls = %d, want 1", f.tx.calls)
	}
	if f.tx.result != nil {
		t.Errorf("transaction returned %v, want nil so the link deletion commits", f.tx.result)
	}
}

// A sign-up without the advisory lock can register the same address
// concurrently, which only the UNIQUE constraint catches (SPEC-014).
func TestConfirmEmailChangeCommand_Execute_UniqueViolation_RollsBackThenDeletesLink(t *testing.T) {
	f := newConfirmEmailChangeFixture(t)
	req := f.request(t, time.Hour)
	f.expectLocked(req, req)
	f.expectNoOtherOwner()
	f.notifs.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)
	f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(user.ErrEmailTaken)
	f.changes.EXPECT().Delete(inTxMatcher{}, req.ID()).Return(nil)

	if err := f.execute(changePlainToken); !errors.Is(err, user.ErrEmailTaken) {
		t.Fatalf("error = %v, want ErrEmailTaken", err)
	}
	if f.tx.calls != 2 {
		t.Errorf("RunInTx calls = %d, want 2 (the rolled-back change and the deletion)", f.tx.calls)
	}
}

func TestConfirmEmailChangeCommand_Execute_UniqueViolationThenDeleteFails_ReturnsError(t *testing.T) {
	f := newConfirmEmailChangeFixture(t)
	req := f.request(t, time.Hour)
	f.expectLocked(req, req)
	f.expectNoOtherOwner()
	f.notifs.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)
	f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(user.ErrEmailTaken)
	f.changes.EXPECT().Delete(gomock.Any(), req.ID()).Return(errDBFailure)

	if err := f.execute(changePlainToken); !errors.Is(err, errDBFailure) {
		t.Fatalf("error = %v, want %v", err, errDBFailure)
	}
}

func TestConfirmEmailChangeCommand_Execute_StepFails_ReturnsErrorAndRollsBack(t *testing.T) {
	cases := []struct {
		name   string
		expect func(f *confirmEmailChangeFixture)
	}{
		{
			name: "email lock fails",
			expect: func(f *confirmEmailChangeFixture) {
				f.users.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(errDBFailure)
			},
		},
		{
			name: caseRowLockFails,
			expect: func(f *confirmEmailChangeFixture) {
				f.users.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
				f.users.EXPECT().FindByIDForUpdate(gomock.Any(), gomock.Any()).Return(nil, errDBFailure)
			},
		},
		{
			name: "owner lookup fails",
			expect: func(f *confirmEmailChangeFixture) {
				req := f.request(t, time.Hour)
				f.users.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
				f.users.EXPECT().FindByIDForUpdate(gomock.Any(), gomock.Any()).Return(f.user, nil)
				f.changes.EXPECT().FindByTokenHashForUpdate(gomock.Any(), gomock.Any()).Return(req, nil)
				f.users.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil, errDBFailure)
			},
		},
		{
			name: "update fails",
			expect: func(f *confirmEmailChangeFixture) {
				req := f.request(t, time.Hour)
				f.users.EXPECT().LockEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil)
				f.users.EXPECT().FindByIDForUpdate(gomock.Any(), gomock.Any()).Return(f.user, nil)
				f.changes.EXPECT().FindByTokenHashForUpdate(gomock.Any(), gomock.Any()).Return(req, nil)
				f.users.EXPECT().FindAllByEmailIgnoringCase(gomock.Any(), gomock.Any()).Return(nil, nil)
				f.notifs.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil)
				f.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(errDBFailure)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newConfirmEmailChangeFixture(t)
			f.changes.EXPECT().FindByTokenHash(gomock.Any(), f.hash).Return(f.request(t, time.Hour), nil)
			tc.expect(f)

			if err := f.execute(changePlainToken); !errors.Is(err, errDBFailure) {
				t.Fatalf("error = %v, want %v", err, errDBFailure)
			}
			if f.tx.calls != 1 {
				t.Errorf("RunInTx calls = %d, want 1", f.tx.calls)
			}
			if f.tx.result == nil {
				t.Error("transaction returned nil, want an error so it rolls back")
			}
		})
	}
}
