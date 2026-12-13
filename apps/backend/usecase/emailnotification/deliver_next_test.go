package emailnotification_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	en "github.com/Haya372/ai-trial/backend/domain/emailnotification"
	enmock "github.com/Haya372/ai-trial/backend/domain/emailnotification/generated"
	enuc "github.com/Haya372/ai-trial/backend/usecase/emailnotification"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

var baseTime = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

const (
	kindPasswordReset = "password_reset"
	paramKeyResetURL  = "reset_url"
)

var errStoredAddressInvalidUC = errors.New("stored address is not a valid email")

// fakeTransport is a controllable EmailTransport for tests.
type fakeTransport struct {
	result en.SendResult
}

func (f *fakeTransport) Send(_ context.Context, _ en.Email) en.SendResult { return f.result }

func newSender(t *testing.T) en.Sender {
	t.Helper()
	s, err := en.NewSender("Test Service", "noreply@example.com")
	if err != nil {
		t.Fatalf("new sender: %v", err)
	}
	return s
}

func newKind(t *testing.T) en.EmailKind {
	t.Helper()
	k, err := en.NewEmailKind(kindPasswordReset)
	if err != nil {
		t.Fatalf("new kind: %v", err)
	}
	return k
}

func newRegistry(t *testing.T, kind en.EmailKind) en.TemplateRegistry {
	t.Helper()
	tmpl, err := en.NewEmailTemplate("Reset your password", "Click {{.reset_url}}", []string{paramKeyResetURL})
	if err != nil {
		t.Fatalf("new template: %v", err)
	}
	return en.NewTemplateRegistry(map[en.EmailKind]en.EmailTemplate{kind: tmpl})
}

// newPendingNotification builds a claimed notification ready for Send.
func newPendingNotification(t *testing.T, kind en.EmailKind) en.EmailNotification {
	t.Helper()
	recipient, err := en.NewRecipientEmail("user@example.com")
	if err != nil {
		t.Fatalf("new recipient: %v", err)
	}
	params := en.NewTemplateParams(map[string]string{paramKeyResetURL: "https://example.com/reset?t=abc"})
	nextAttemptAt := baseTime.Add(en.ClaimLease)
	n, err := en.Restore(en.RestoreParams{
		ID:             uuid.New(),
		UserID:         uuid.New(),
		Recipient:      recipient,
		Kind:           kind,
		Status:         en.StatusPending,
		AttemptCount:   1,
		RequestedAt:    baseTime.Add(-time.Minute),
		NextAttemptAt:  &nextAttemptAt,
		TemplateParams: params,
	})
	if err != nil {
		t.Fatalf("restore notification: %v", err)
	}
	return n
}

// --- Tests ---

func TestDeliverNextEmailCommand_Execute_NoneWhenNoDueNotification(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)

	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(nil, nil)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   &fakeTransport{},
		Tx:          &testutil.MarkingTxManager{},
		Clock:       testutil.FixedClock{Time: baseTime},
		Registry:    en.NewTemplateRegistry(nil),
		Sender:      newSender(t),
		SendTimeout: time.Second,
	})

	result, err := cmd.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != enuc.OutcomeNone {
		t.Errorf("outcome = %v, want None", result.Outcome)
	}
}

func TestDeliverNextEmailCommand_Execute_FailedWhenUnrestorable_MarkSucceeds(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)

	unrestorable := &en.UnrestorableRecordError{
		ID:     uuid.New(),
		UserID: uuid.New(),
		Kind:   kindPasswordReset,
		Err:    errStoredAddressInvalidUC,
	}
	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(nil, unrestorable)
	repo.EXPECT().MarkInvalidRecord(testutil.InTx{}, unrestorable.ID).Return(nil)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   &fakeTransport{},
		Tx:          &testutil.MarkingTxManager{},
		Clock:       testutil.FixedClock{Time: baseTime},
		Registry:    en.NewTemplateRegistry(nil),
		Sender:      newSender(t),
		SendTimeout: time.Second,
	})

	result, err := cmd.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != enuc.OutcomeFailed {
		t.Errorf("outcome = %v, want Failed", result.Outcome)
	}
	if result.FailureCode != en.FailureInvalidRecord {
		t.Errorf("failure code = %v, want invalid_record", result.FailureCode)
	}
	if result.NotificationID != unrestorable.ID {
		t.Errorf("notification id = %v, want %v", result.NotificationID, unrestorable.ID)
	}
}

func TestDeliverNextEmailCommand_Execute_FailedWhenWorkerInterrupted(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)
	kind := newKind(t)

	// A notification at MaxAttempts already claimed — Claim returns a failed entity.
	recipient, err := en.NewRecipientEmail("user@example.com")
	if err != nil {
		t.Fatalf("en.NewRecipientEmail: %v", err)
	}
	params := en.NewTemplateParams(map[string]string{paramKeyResetURL: "https://example.com/r"})
	nextAttempt := baseTime
	maxed, err := en.Restore(en.RestoreParams{
		ID:             uuid.New(),
		UserID:         uuid.New(),
		Recipient:      recipient,
		Kind:           kind,
		Status:         en.StatusPending,
		AttemptCount:   en.MaxAttempts,
		RequestedAt:    baseTime.Add(-time.Minute),
		NextAttemptAt:  &nextAttempt,
		TemplateParams: params,
	})
	if err != nil {
		t.Fatalf("restore notification: %v", err)
	}
	claimed, err := maxed.Claim(baseTime)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.Status() != en.StatusFailed {
		t.Fatalf("expected failed after claim at max attempts, got %v", claimed.Status())
	}

	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(maxed, nil)
	repo.EXPECT().SaveClaim(testutil.InTx{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, n en.EmailNotification) error {
			if n.Status() != en.StatusFailed {
				t.Errorf("SaveClaim: expected failed, got %v", n.Status())
			}
			return nil
		},
	)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   &fakeTransport{},
		Tx:          &testutil.MarkingTxManager{},
		Clock:       testutil.FixedClock{Time: baseTime},
		Registry:    newRegistry(t, kind),
		Sender:      newSender(t),
		SendTimeout: time.Second,
	})

	result, err := cmd.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != enuc.OutcomeFailed {
		t.Errorf("outcome = %v, want Failed", result.Outcome)
	}
	if result.FailureCode != en.FailureWorkerInterrupted {
		t.Errorf("failure code = %v, want worker_interrupted", result.FailureCode)
	}
}

func TestDeliverNextEmailCommand_Execute_FailedWhenTemplateRenderFails(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)
	kind := newKind(t)
	n := newPendingNotification(t, kind)

	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(n, nil)
	repo.EXPECT().SaveClaim(testutil.InTx{}, gomock.Any()).Return(nil)
	repo.EXPECT().RecordResult(testutil.InTx{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, result en.EmailNotification) (bool, error) {
			if result.Status() != en.StatusFailed {
				t.Errorf("expected failed, got %v", result.Status())
			}
			code, _ := result.LastFailureCode()
			if code != en.FailureTemplateRenderFailed {
				t.Errorf("failure code = %v, want template_render_failed", code)
			}
			return true, nil
		},
	)

	// Registry with no template for kind → Render will fail.
	emptyRegistry := en.NewTemplateRegistry(nil)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   &fakeTransport{result: en.SendAccepted()},
		Tx:          &testutil.MarkingTxManager{},
		Clock:       testutil.FixedClock{Time: baseTime},
		Registry:    emptyRegistry,
		Sender:      newSender(t),
		SendTimeout: time.Second,
	})

	result, err := cmd.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != enuc.OutcomeFailed {
		t.Errorf("outcome = %v, want Failed", result.Outcome)
	}
}

func TestDeliverNextEmailCommand_Execute_SentSuccessfully(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)
	kind := newKind(t)
	n := newPendingNotification(t, kind)

	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(n, nil)
	repo.EXPECT().SaveClaim(testutil.InTx{}, gomock.Any()).Return(nil)
	repo.EXPECT().RecordResult(testutil.InTx{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, result en.EmailNotification) (bool, error) {
			if result.Status() != en.StatusSent {
				t.Errorf("expected sent, got %v", result.Status())
			}
			return true, nil
		},
	)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   &fakeTransport{result: en.SendAccepted()},
		Tx:          &testutil.MarkingTxManager{},
		Clock:       testutil.FixedClock{Time: baseTime},
		Registry:    newRegistry(t, kind),
		Sender:      newSender(t),
		SendTimeout: time.Second,
	})

	result, err := cmd.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != enuc.OutcomeSent {
		t.Errorf("outcome = %v, want Sent", result.Outcome)
	}
	if result.NotificationID != n.ID() {
		t.Errorf("notification id = %v, want %v", result.NotificationID, n.ID())
	}
	if result.RequestedAt != n.RequestedAt() {
		t.Errorf("requested at = %v, want %v", result.RequestedAt, n.RequestedAt())
	}
	if result.SentAt.IsZero() {
		t.Error("sent at is zero")
	}
}

func TestDeliverNextEmailCommand_Execute_RetryScheduledForTransientFailure(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)
	kind := newKind(t)
	n := newPendingNotification(t, kind)

	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(n, nil)
	repo.EXPECT().SaveClaim(testutil.InTx{}, gomock.Any()).Return(nil)
	repo.EXPECT().RecordResult(testutil.InTx{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, result en.EmailNotification) (bool, error) {
			if result.Status() != en.StatusPending {
				t.Errorf("expected pending (retry), got %v", result.Status())
			}
			code, _ := result.LastFailureCode()
			if code != en.FailureTimeout {
				t.Errorf("failure code = %v, want timeout", code)
			}
			return true, nil
		},
	)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   &fakeTransport{result: en.SendFailed(en.FailureTimeout)},
		Tx:          &testutil.MarkingTxManager{},
		Clock:       testutil.FixedClock{Time: baseTime},
		Registry:    newRegistry(t, kind),
		Sender:      newSender(t),
		SendTimeout: time.Second,
	})

	result, err := cmd.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != enuc.OutcomeRetryScheduled {
		t.Errorf("outcome = %v, want RetryScheduled", result.Outcome)
	}
	if result.FailureCode != en.FailureTimeout {
		t.Errorf("failure code = %v, want timeout", result.FailureCode)
	}
}

// advancingClock returns each time in turn and repeats the last one.
type advancingClock struct {
	times []time.Time
}

func (c *advancingClock) Now() time.Time {
	now := c.times[0]
	if len(c.times) > 1 {
		c.times = c.times[1:]
	}
	return now
}

func TestDeliverNextEmailCommand_Execute_RetryDelayStartsAtFailure(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)
	kind := newKind(t)
	n := newPendingNotification(t, kind)
	failedAt := baseTime.Add(30 * time.Second)

	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(n, nil)
	repo.EXPECT().SaveClaim(testutil.InTx{}, gomock.Any()).Return(nil)
	repo.EXPECT().RecordResult(testutil.InTx{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, result en.EmailNotification) (bool, error) {
			next, _ := result.NextAttemptAt()
			// The claim makes this the second attempt, which is retried 20
			// seconds after the failure, not after the claim (SPEC-010).
			if want := failedAt.Add(20 * time.Second); !next.Equal(want) {
				t.Errorf("next attempt at = %v, want %v", next, want)
			}
			return true, nil
		},
	)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   &fakeTransport{result: en.SendFailed(en.FailureTimeout)},
		Tx:          &testutil.MarkingTxManager{},
		Clock:       &advancingClock{times: []time.Time{baseTime, failedAt}},
		Registry:    newRegistry(t, kind),
		Sender:      newSender(t),
		SendTimeout: time.Second,
	})

	if _, err := cmd.Execute(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeliverNextEmailCommand_Execute_FailedForPermanentTransportError(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)
	kind := newKind(t)
	n := newPendingNotification(t, kind)

	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(n, nil)
	repo.EXPECT().SaveClaim(testutil.InTx{}, gomock.Any()).Return(nil)
	repo.EXPECT().RecordResult(testutil.InTx{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, result en.EmailNotification) (bool, error) {
			if result.Status() != en.StatusFailed {
				t.Errorf("expected failed, got %v", result.Status())
			}
			return true, nil
		},
	)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   &fakeTransport{result: en.SendFailed(en.FailureRecipientRejected)},
		Tx:          &testutil.MarkingTxManager{},
		Clock:       testutil.FixedClock{Time: baseTime},
		Registry:    newRegistry(t, kind),
		Sender:      newSender(t),
		SendTimeout: time.Second,
	})

	result, err := cmd.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != enuc.OutcomeFailed {
		t.Errorf("outcome = %v, want Failed", result.Outcome)
	}
}

func TestDeliverNextEmailCommand_Execute_DiscardedWhenRecordResultReturnsFalse(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)
	kind := newKind(t)
	n := newPendingNotification(t, kind)

	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(n, nil)
	repo.EXPECT().SaveClaim(testutil.InTx{}, gomock.Any()).Return(nil)
	repo.EXPECT().RecordResult(testutil.InTx{}, gomock.Any()).Return(false, nil)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   &fakeTransport{result: en.SendAccepted()},
		Tx:          &testutil.MarkingTxManager{},
		Clock:       testutil.FixedClock{Time: baseTime},
		Registry:    newRegistry(t, kind),
		Sender:      newSender(t),
		SendTimeout: time.Second,
	})

	result, err := cmd.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != enuc.OutcomeDiscarded {
		t.Errorf("outcome = %v, want Discarded", result.Outcome)
	}
}

var errRecordResultFailed = errors.New("record result failed")

func TestDeliverNextEmailCommand_Execute_ErrorAfterClaimCarriesNotification(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result en.SendResult
	}{
		{name: "after accepted", result: en.SendAccepted()},
		{name: "after failure", result: en.SendFailed(en.FailureTimeout)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := enmock.NewMockRepository(ctrl)
			kind := newKind(t)
			n := newPendingNotification(t, kind)

			repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(n, nil)
			repo.EXPECT().SaveClaim(testutil.InTx{}, gomock.Any()).Return(nil)
			repo.EXPECT().RecordResult(testutil.InTx{}, gomock.Any()).Return(false, errRecordResultFailed)

			cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
				Repo:        repo,
				Transport:   &fakeTransport{result: tc.result},
				Tx:          &testutil.MarkingTxManager{},
				Clock:       testutil.FixedClock{Time: baseTime},
				Registry:    newRegistry(t, kind),
				Sender:      newSender(t),
				SendTimeout: time.Second,
			})

			result, err := cmd.Execute(context.Background())
			if !errors.Is(err, errRecordResultFailed) {
				t.Fatalf("error = %v, want %v", err, errRecordResultFailed)
			}
			// The worker logs these so an operator can find the notification
			// that may be sent again after its claim expires.
			if result.NotificationID != n.ID() || result.UserID != n.UserID() {
				t.Errorf("result = %+v, want notification %s of user %s", result, n.ID(), n.UserID())
			}
		})
	}
}

func TestDeliverNextEmailCommand_Execute_MarkInvalidRecordErrorCarriesNotification(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)
	unrestorable := &en.UnrestorableRecordError{ID: uuid.New(), UserID: uuid.New(), Err: errStoredAddressInvalidUC}
	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(nil, unrestorable)
	repo.EXPECT().MarkInvalidRecord(testutil.InTx{}, unrestorable.ID).Return(errRecordResultFailed)

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:      repo,
		Transport: &fakeTransport{},
		Tx:        &testutil.MarkingTxManager{},
		Clock:     testutil.FixedClock{Time: baseTime},
		Registry:  en.NewTemplateRegistry(nil),
		Sender:    newSender(t),
	})

	result, err := cmd.Execute(context.Background())
	if !errors.Is(err, errRecordResultFailed) {
		t.Fatalf("error = %v, want %v", err, errRecordResultFailed)
	}
	if result.NotificationID != unrestorable.ID || result.UserID != unrestorable.UserID {
		t.Errorf("result = %+v, want notification %s of user %s", result, unrestorable.ID, unrestorable.UserID)
	}
}

func TestDeliverNextEmailCommand_Execute_TimeoutTreatedAsTransient(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := enmock.NewMockRepository(ctrl)
	kind := newKind(t)
	n := newPendingNotification(t, kind)

	repo.EXPECT().FindDueForUpdate(testutil.InTx{}, baseTime).Return(n, nil)
	repo.EXPECT().SaveClaim(testutil.InTx{}, gomock.Any()).Return(nil)
	repo.EXPECT().RecordResult(testutil.InTx{}, gomock.Any()).DoAndReturn(
		func(_ context.Context, result en.EmailNotification) (bool, error) {
			code, _ := result.LastFailureCode()
			if code != en.FailureTimeout {
				t.Errorf("expected timeout failure code after send timeout, got %v", code)
			}
			return true, nil
		},
	)

	// A transport that blocks longer than the configured SendTimeout.
	slow := &slowTransport{block: 200 * time.Millisecond}

	cmd := enuc.NewDeliverNextEmailCommand(enuc.DeliverNextEmailCommandParams{
		Repo:        repo,
		Transport:   slow,
		Tx:          &testutil.MarkingTxManager{},
		Clock:       testutil.FixedClock{Time: baseTime},
		Registry:    newRegistry(t, kind),
		Sender:      newSender(t),
		SendTimeout: 10 * time.Millisecond,
	})

	result, err := cmd.Execute(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != enuc.OutcomeRetryScheduled {
		t.Errorf("outcome = %v, want RetryScheduled (timeout is transient at attempt 1)", result.Outcome)
	}
}

// slowTransport simulates a transport that blocks until released.
type slowTransport struct {
	block time.Duration
}

func (s *slowTransport) Send(ctx context.Context, _ en.Email) en.SendResult {
	select {
	case <-time.After(s.block):
		return en.SendAccepted()
	case <-ctx.Done():
		return en.SendFailed(en.FailureTimeout)
	}
}
