//go:build integration

package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	en "github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func newEmailNotificationRepo() en.Repository {
	return repository.NewEmailNotificationRepository(testPool, testLogger, testTracerProvider)
}

// dbNow is truncated to microseconds, the resolution of TIMESTAMPTZ, so a
// stored time compares equal to the one written.
func dbNow() time.Time {
	return time.Now().UTC().Truncate(time.Microsecond)
}

func newTestNotification(t *testing.T, userID uuid.UUID, now time.Time) en.EmailNotification {
	t.Helper()
	email, err := user.NewEmail("to@example.com")
	if err != nil {
		t.Fatalf("build email: %v", err)
	}
	kind, err := en.NewEmailKind("password_reset")
	if err != nil {
		t.Fatalf("build kind: %v", err)
	}
	tmpl, err := en.NewEmailTemplate("Reset", "{{.reset_url}}", []string{"reset_url"})
	if err != nil {
		t.Fatalf("build template: %v", err)
	}
	params := en.NewTemplateParams(map[string]string{"reset_url": "https://example.com/reset?t=abc"})
	n, err := en.New(
		uuid.New(), user.New(userID, email, "To", user.NewPasswordFromHash("hash")), kind, params,
		en.NewTemplateRegistry(map[en.EmailKind]en.EmailTemplate{kind: tmpl}), now,
	)
	if err != nil {
		t.Fatalf("build notification: %v", err)
	}
	return n
}

func createTestNotification(t *testing.T, userID uuid.UUID, now time.Time) en.EmailNotification {
	t.Helper()
	n := newTestNotification(t, userID, now)
	if err := runTx(func(ctx context.Context) error {
		return newEmailNotificationRepo().Create(ctx, n)
	}); err != nil {
		t.Fatalf("create notification: %v", err)
	}
	return n
}

// claimInTx claims one due notification and commits the claim.
func claimInTx(t *testing.T, now time.Time) en.EmailNotification {
	t.Helper()
	repo := newEmailNotificationRepo()
	var claimed en.EmailNotification
	err := db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		found, err := repo.FindDueForUpdate(ctx, now)
		if err != nil || found == nil {
			return err
		}
		claimed, err = found.Claim(now)
		if err != nil {
			return err
		}
		return repo.SaveClaim(ctx, claimed)
	})
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed == nil {
		t.Fatal("no due notification to claim")
	}
	return claimed
}

// findStored reads the notification back through FindDueForUpdate with a
// far-future now, so it is returned whatever its next attempt time is.
func findStored(t *testing.T) en.EmailNotification {
	t.Helper()
	var found en.EmailNotification
	runInTestTx(t, func(ctx context.Context) {
		var err error
		found, err = newEmailNotificationRepo().FindDueForUpdate(ctx, time.Now().Add(24*time.Hour))
		if err != nil {
			t.Fatalf("find due: %v", err)
		}
	})
	return found
}

type storedRow struct {
	status          string
	attemptCount    int
	nextAttemptAt   *time.Time
	sentAt          *time.Time
	lastFailureCode *string
	templateParams  string
}

func readStoredRow(t *testing.T, id uuid.UUID) storedRow {
	t.Helper()
	var r storedRow
	err := testPool.QueryRow(context.Background(), `
		SELECT status, attempt_count, next_attempt_at, sent_at, last_failure_code, template_params::text
		FROM email_notifications WHERE id = $1`, id,
	).Scan(&r.status, &r.attemptCount, &r.nextAttemptAt, &r.sentAt, &r.lastFailureCode, &r.templateParams)
	if err != nil {
		t.Fatalf("read stored row: %v", err)
	}
	return r
}

func TestEmailNotificationRepository_Create_StoresPendingNotification(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	want := createTestNotification(t, u.ID(), now)

	got := findStored(t)
	if got == nil {
		t.Fatal("expected the created notification, got nil")
	}
	if got.ID() != want.ID() || got.UserID() != u.ID() {
		t.Errorf("ids = (%v, %v), want (%v, %v)", got.ID(), got.UserID(), want.ID(), u.ID())
	}
	if got.Recipient() != want.Recipient() || got.Kind() != want.Kind() {
		t.Errorf("recipient/kind = (%v, %v), want (%v, %v)", got.Recipient(), got.Kind(), want.Recipient(), want.Kind())
	}
	if got.Status() != en.StatusPending || got.AttemptCount() != 0 {
		t.Errorf("status/attempts = (%v, %d), want (pending, 0)", got.Status(), got.AttemptCount())
	}
	if !got.RequestedAt().Equal(now) {
		t.Errorf("requested at = %v, want %v", got.RequestedAt(), now)
	}
	if next, ok := got.NextAttemptAt(); !ok || !next.Equal(now) {
		t.Errorf("next attempt at = (%v, %v), want (%v, true)", next, ok, now)
	}
	if got.TemplateParams().Values()["reset_url"] != "https://example.com/reset?t=abc" {
		t.Errorf("template params = %v", got.TemplateParams().Values())
	}
}

func TestEmailNotificationRepository_Create_JoinsCallerTransaction(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	repo := newEmailNotificationRepo()

	runInTestTx(t, func(ctx context.Context) {
		if err := repo.Create(ctx, newTestNotification(t, u.ID(), dbNow())); err != nil {
			t.Fatalf("create: %v", err)
		}
	})

	if got := findStored(t); got != nil {
		t.Errorf("expected the rolled back notification to be gone, got %v", got.ID())
	}
}

func TestEmailNotificationRepository_FindDueForUpdate_ReturnsNilWhenNoneIsDue(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	createTestNotification(t, u.ID(), now.Add(time.Minute))

	runInTestTx(t, func(ctx context.Context) {
		got, err := newEmailNotificationRepo().FindDueForUpdate(ctx, now)
		if err != nil {
			t.Fatalf("find due: %v", err)
		}
		if got != nil {
			t.Errorf("expected nil, got %v", got.ID())
		}
	})
}

func TestEmailNotificationRepository_FindDueForUpdate_SkipsTerminalNotifications(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	createTestNotification(t, u.ID(), now)
	claimed := claimInTx(t, now)
	sent, err := claimed.MarkSent(now)
	if err != nil {
		t.Fatalf("mark sent: %v", err)
	}
	if ok, err := runTxValue(func(ctx context.Context) (bool, error) {
		return newEmailNotificationRepo().RecordResult(ctx, sent)
	}); err != nil || !ok {
		t.Fatalf("record result = (%v, %v), want (true, nil)", ok, err)
	}

	if got := findStored(t); got != nil {
		t.Errorf("expected a sent notification not to be due, got %v", got.ID())
	}
}

func TestEmailNotificationRepository_FindDueForUpdate_ReturnsTheEarliestDue(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	createTestNotification(t, u.ID(), now.Add(-time.Second))
	earliest := createTestNotification(t, u.ID(), now.Add(-time.Minute))

	runInTestTx(t, func(ctx context.Context) {
		got, err := newEmailNotificationRepo().FindDueForUpdate(ctx, now)
		if err != nil {
			t.Fatalf("find due: %v", err)
		}
		if got == nil || got.ID() != earliest.ID() {
			t.Errorf("expected %v, got %v", earliest.ID(), got)
		}
	})
}

func TestEmailNotificationRepository_FindDueForUpdate_RequiresTransaction(t *testing.T) {
	setupTest(t)

	_, err := newEmailNotificationRepo().FindDueForUpdate(context.Background(), dbNow())
	if err == nil {
		t.Fatal("expected an error outside a transaction")
	}
}

func TestEmailNotificationRepository_SaveClaim_RequiresTransaction(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	n := createTestNotification(t, u.ID(), now)
	claimed, err := n.Claim(now)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	if err := newEmailNotificationRepo().SaveClaim(context.Background(), claimed); err == nil {
		t.Fatal("expected an error outside a transaction")
	}
}

func TestEmailNotificationRepository_SaveClaim_IncrementsAttemptAndExtendsLease(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	n := createTestNotification(t, u.ID(), now)

	claimInTx(t, now)

	row := readStoredRow(t, n.ID())
	if row.status != string(en.StatusPending) || row.attemptCount != 1 {
		t.Errorf("status/attempts = (%s, %d), want (pending, 1)", row.status, row.attemptCount)
	}
	if row.nextAttemptAt == nil || !row.nextAttemptAt.Equal(now.Add(en.ClaimLease)) {
		t.Errorf("next attempt at = %v, want %v", row.nextAttemptAt, now.Add(en.ClaimLease))
	}
}

func TestEmailNotificationRepository_SaveClaim_FailsAnInterruptedThirdAttempt(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	n := createTestNotification(t, u.ID(), now)
	// Each claim's lease expires without a result, as when the worker stops.
	for i := range en.MaxAttempts {
		claimInTx(t, now.Add(time.Duration(i)*2*en.ClaimLease))
	}

	claimed := claimInTx(t, now.Add(en.MaxAttempts*2*en.ClaimLease))

	if claimed.Status() != en.StatusFailed {
		t.Fatalf("status = %v, want failed", claimed.Status())
	}
	row := readStoredRow(t, n.ID())
	if row.status != string(en.StatusFailed) || row.attemptCount != en.MaxAttempts {
		t.Errorf("status/attempts = (%s, %d), want (failed, %d)", row.status, row.attemptCount, en.MaxAttempts)
	}
	if row.lastFailureCode == nil || *row.lastFailureCode != string(en.FailureWorkerInterrupted) {
		t.Errorf("last failure code = %v, want worker_interrupted", row.lastFailureCode)
	}
	if row.nextAttemptAt != nil {
		t.Errorf("next attempt at = %v, want NULL", row.nextAttemptAt)
	}
	if row.templateParams != "{}" {
		t.Errorf("template params = %s, want {}", row.templateParams)
	}
}

func TestEmailNotificationRepository_RecordResult_MarksSentAndClearsParams(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	n := createTestNotification(t, u.ID(), now)
	sent, err := claimInTx(t, now).MarkSent(now.Add(time.Second))
	if err != nil {
		t.Fatalf("mark sent: %v", err)
	}

	ok, err := runTxValue(func(ctx context.Context) (bool, error) {
		return newEmailNotificationRepo().RecordResult(ctx, sent)
	})
	if err != nil || !ok {
		t.Fatalf("record result = (%v, %v), want (true, nil)", ok, err)
	}

	row := readStoredRow(t, n.ID())
	if row.status != string(en.StatusSent) || row.nextAttemptAt != nil || row.lastFailureCode != nil {
		t.Errorf("row = %+v, want sent with no next attempt and no failure code", row)
	}
	if row.sentAt == nil || !row.sentAt.Equal(now.Add(time.Second)) {
		t.Errorf("sent at = %v, want %v", row.sentAt, now.Add(time.Second))
	}
	if row.templateParams != "{}" {
		t.Errorf("template params = %s, want {}", row.templateParams)
	}
}

func TestEmailNotificationRepository_RecordResult_SchedulesRetryForTransientFailure(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	n := createTestNotification(t, u.ID(), now)
	retry, err := claimInTx(t, now).RecordFailure(en.FailureTimeout, now)
	if err != nil {
		t.Fatalf("record failure: %v", err)
	}

	ok, err := runTxValue(func(ctx context.Context) (bool, error) {
		return newEmailNotificationRepo().RecordResult(ctx, retry)
	})
	if err != nil || !ok {
		t.Fatalf("record result = (%v, %v), want (true, nil)", ok, err)
	}

	row := readStoredRow(t, n.ID())
	wantNext, _ := retry.NextAttemptAt()
	if row.status != string(en.StatusPending) || row.nextAttemptAt == nil || !row.nextAttemptAt.Equal(wantNext) {
		t.Errorf("status/next = (%s, %v), want (pending, %v)", row.status, row.nextAttemptAt, wantNext)
	}
	if row.lastFailureCode == nil || *row.lastFailureCode != string(en.FailureTimeout) {
		t.Errorf("last failure code = %v, want timeout", row.lastFailureCode)
	}
	if row.templateParams == "{}" {
		t.Error("expected template params to be kept while pending")
	}
}

func TestEmailNotificationRepository_RecordResult_FailsAndClearsParams(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	n := createTestNotification(t, u.ID(), now)
	failed, err := claimInTx(t, now).RecordFailure(en.FailureRecipientRejected, now)
	if err != nil {
		t.Fatalf("record failure: %v", err)
	}

	ok, err := runTxValue(func(ctx context.Context) (bool, error) {
		return newEmailNotificationRepo().RecordResult(ctx, failed)
	})
	if err != nil || !ok {
		t.Fatalf("record result = (%v, %v), want (true, nil)", ok, err)
	}

	row := readStoredRow(t, n.ID())
	if row.status != string(en.StatusFailed) || row.nextAttemptAt != nil || row.templateParams != "{}" {
		t.Errorf("row = %+v, want failed with no next attempt and empty params", row)
	}
	if row.lastFailureCode == nil || *row.lastFailureCode != string(en.FailureRecipientRejected) {
		t.Errorf("last failure code = %v, want recipient_rejected", row.lastFailureCode)
	}
}

func TestEmailNotificationRepository_RecordResult_DiscardsResultAfterAnotherClaim(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	n := createTestNotification(t, u.ID(), now)
	first := claimInTx(t, now)
	// The first claim's lease expires and another worker claims the row.
	claimInTx(t, now.Add(2*en.ClaimLease))
	staleResult, err := first.MarkSent(now)
	if err != nil {
		t.Fatalf("mark sent: %v", err)
	}

	ok, err := runTxValue(func(ctx context.Context) (bool, error) {
		return newEmailNotificationRepo().RecordResult(ctx, staleResult)
	})
	if err != nil {
		t.Fatalf("record result: %v", err)
	}
	if ok {
		t.Error("expected the stale result to be discarded")
	}
	if row := readStoredRow(t, n.ID()); row.status != string(en.StatusPending) || row.attemptCount != 2 {
		t.Errorf("status/attempts = (%s, %d), want (pending, 2)", row.status, row.attemptCount)
	}
}

func TestEmailNotificationRepository_RecordResult_DiscardsResultForDeletedNotification(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	createTestNotification(t, u.ID(), now)
	sent, err := claimInTx(t, now).MarkSent(now)
	if err != nil {
		t.Fatalf("mark sent: %v", err)
	}
	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID()); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	ok, err := runTxValue(func(ctx context.Context) (bool, error) {
		return newEmailNotificationRepo().RecordResult(ctx, sent)
	})
	if err != nil || ok {
		t.Errorf("record result = (%v, %v), want (false, nil)", ok, err)
	}
}

func TestEmailNotificationRepository_ConcurrentClaimsNeverClaimTheSameRow(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	// Workers hold a connection each until all have tried, so they must fit
	// in the pool; one row fewer leaves a worker that finds nothing.
	workers := int(testPool.Config().MaxConns)
	rows := workers - 1
	for range rows {
		createTestNotification(t, u.ID(), now)
	}

	repo := newEmailNotificationRepo()
	txm := db.NewPgxTxManager(testPool)
	// Every worker holds its lock until all have tried to claim, so a row
	// claimed twice cannot hide behind a commit that finished early.
	var tried sync.WaitGroup
	tried.Add(workers)
	results := make(chan uuid.UUID, workers)
	errs := make(chan error, workers)
	var done sync.WaitGroup
	for range workers {
		done.Go(func() {
			// A worker whose transaction fails to begin must still release
			// the others, or they wait forever holding their connections.
			var once sync.Once
			markTried := func() { once.Do(tried.Done) }
			defer markTried()
			err := txm.RunInTx(context.Background(), func(ctx context.Context) error {
				found, err := repo.FindDueForUpdate(ctx, now)
				markTried()
				if err != nil || found == nil {
					return err
				}
				claimed, err := found.Claim(now)
				if err != nil {
					return err
				}
				if err := repo.SaveClaim(ctx, claimed); err != nil {
					return err
				}
				tried.Wait()
				results <- claimed.ID()
				return nil
			})
			if err != nil {
				errs <- err
			}
		})
	}
	done.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Errorf("claim: %v", err)
	}
	seen := map[uuid.UUID]bool{}
	for id := range results {
		if seen[id] {
			t.Errorf("notification %v was claimed twice", id)
		}
		seen[id] = true
	}
	if len(seen) != rows {
		t.Errorf("claimed %d notifications, want %d", len(seen), rows)
	}
}

func TestEmailNotificationTable_RejectsTerminalRowWithParams(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)

	_, err := testPool.Exec(context.Background(), `
		INSERT INTO email_notifications (user_id, recipient_email, kind, status, template_params, last_failure_code)
		VALUES ($1, 'to@example.com', 'password_reset', 'failed', '{"k":"v"}', 'timeout')`, u.ID())

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("expected a check violation, got %v", err)
	}
}

func TestEmailNotificationRepository_MarkInvalidRecord_FailsAnUnrestorableRowAndUnblocksTheQueue(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	// A failure code removed by a later deploy makes the row unrestorable.
	var brokenID uuid.UUID
	err := testPool.QueryRow(context.Background(), `
		INSERT INTO email_notifications (
			user_id, recipient_email, kind, status, template_params, next_attempt_at, last_failure_code
		) VALUES ($1, 'to@example.com', 'password_reset', 'pending', '{"reset_url":"x"}', $2, 'removed_code')
		RETURNING id`, u.ID(), now.Add(-time.Second),
	).Scan(&brokenID)
	if err != nil {
		t.Fatalf("insert broken row: %v", err)
	}
	healthy := createTestNotification(t, u.ID(), now)

	repo := newEmailNotificationRepo()
	// Committed, unlike runInTestTx, so the stored row can be checked after.
	err = db.NewPgxTxManager(testPool).RunInTx(context.Background(), func(ctx context.Context) error {
		_, err := repo.FindDueForUpdate(ctx, now)
		var unrestorable *en.UnrestorableRecordError
		if !errors.As(err, &unrestorable) || unrestorable.ID != brokenID || unrestorable.UserID != u.ID() {
			t.Fatalf("find due error = %v, want UnrestorableRecordError for %s", err, brokenID)
		}
		if err := repo.MarkInvalidRecord(ctx, brokenID); err != nil {
			t.Fatalf("mark invalid record: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("mark invalid record tx: %v", err)
	}

	r := readStoredRow(t, brokenID)
	if r.status != "failed" || r.lastFailureCode == nil || *r.lastFailureCode != "invalid_record" ||
		r.nextAttemptAt != nil || r.templateParams != "{}" || r.attemptCount != 0 {
		t.Errorf("stored row = %+v, want failed with invalid_record, cleared params and no attempt", r)
	}
	if claimed := claimInTx(t, now); claimed.ID() != healthy.ID() {
		t.Errorf("claimed %s, want the healthy notification %s", claimed.ID(), healthy.ID())
	}
}

// The row FindDueForUpdate locked cannot leave pending before
// MarkInvalidRecord runs, so a non-pending row means broken data.
func TestEmailNotificationRepository_MarkInvalidRecord_FailsForANonPendingRow(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := dbNow()
	createTestNotification(t, u.ID(), now)
	sent, err := claimInTx(t, now).MarkSent(now)
	if err != nil {
		t.Fatalf("mark sent: %v", err)
	}
	if err := runTx(func(ctx context.Context) error {
		_, err := newEmailNotificationRepo().RecordResult(ctx, sent)
		return err
	}); err != nil {
		t.Fatalf("record result: %v", err)
	}

	runInTestTx(t, func(ctx context.Context) {
		if err := newEmailNotificationRepo().MarkInvalidRecord(ctx, sent.ID()); err == nil {
			t.Error("mark invalid record succeeded for a sent row, want an error")
		}
	})
	if r := readStoredRow(t, sent.ID()); r.status != "sent" {
		t.Errorf("status = %s, want sent", r.status)
	}
}
