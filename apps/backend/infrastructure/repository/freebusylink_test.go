//go:build integration

package repository_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func newFreeBusyLinkRepo() freebusylink.Repository {
	return repository.NewFreeBusyLinkRepository(testPool, testTracerProvider)
}

func mustLocalDate(t *testing.T, y int, m time.Month, d int) freebusylink.LocalDate {
	t.Helper()
	ld, err := freebusylink.NewLocalDate(y, m, d)
	if err != nil {
		t.Fatalf("NewLocalDate: %v", err)
	}
	return ld
}

// newTestFreeBusyLink uses Restore rather than Issue so tests can store links
// whose expiry is already past.
func newTestFreeBusyLink(
	t *testing.T, userID uuid.UUID, token string, expiresAt, createdAt time.Time,
) freebusylink.FreeBusyLink {
	t.Helper()
	l, err := freebusylink.Restore(freebusylink.RestoreParams{
		ID:            uuid.New(),
		UserID:        userID,
		TokenHash:     freebusylink.NewToken(token).Hash(),
		RecipientNote: "Sample Inc. Ms. Tanaka",
		StartDate:     mustLocalDate(t, 2027, time.January, 4),
		EndDate:       mustLocalDate(t, 2027, time.February, 28),
		WeekdayMask:   0b0011111,
		StartMinute:   540,
		EndMinute:     1080,
		Timezone:      "Asia/Tokyo",
		ExpiresAt:     expiresAt,
		CreatedAt:     createdAt,
	})
	if err != nil {
		t.Fatalf("restore free/busy link: %v", err)
	}
	return l
}

func createFreeBusyLink(t *testing.T, l freebusylink.FreeBusyLink) freebusylink.FreeBusyLink {
	t.Helper()
	return inTxValue(t, func(ctx context.Context) (freebusylink.FreeBusyLink, error) {
		return newFreeBusyLinkRepo().Create(ctx, l)
	})
}

func assertSameFreeBusyLink(t *testing.T, got, want freebusylink.FreeBusyLink) {
	t.Helper()
	if got.ID() != want.ID() {
		t.Errorf("ID: got %v, want %v", got.ID(), want.ID())
	}
	if got.UserID() != want.UserID() {
		t.Errorf("UserID: got %v, want %v", got.UserID(), want.UserID())
	}
	if got.TokenHash() != want.TokenHash() {
		t.Errorf("TokenHash: got %q, want %q", got.TokenHash(), want.TokenHash())
	}
	if got.RecipientNote() != want.RecipientNote() {
		t.Errorf("RecipientNote: got %q, want %q", got.RecipientNote(), want.RecipientNote())
	}
	if got.StartDate() != want.StartDate() {
		t.Errorf("StartDate: got %v, want %v", got.StartDate(), want.StartDate())
	}
	if got.EndDate() != want.EndDate() {
		t.Errorf("EndDate: got %v, want %v", got.EndDate(), want.EndDate())
	}
	if got.Weekdays().Mask() != want.Weekdays().Mask() {
		t.Errorf("Weekdays: got %b, want %b", got.Weekdays().Mask(), want.Weekdays().Mask())
	}
	if got.TimeWindow() != want.TimeWindow() {
		t.Errorf("TimeWindow: got %+v, want %+v", got.TimeWindow(), want.TimeWindow())
	}
	if got.Timezone().Name() != want.Timezone().Name() {
		t.Errorf("Timezone: got %q, want %q", got.Timezone().Name(), want.Timezone().Name())
	}
	if !got.ExpiresAt().Equal(want.ExpiresAt()) {
		t.Errorf("ExpiresAt: got %v, want %v", got.ExpiresAt(), want.ExpiresAt())
	}
	if !got.CreatedAt().Equal(want.CreatedAt()) {
		t.Errorf("CreatedAt: got %v, want %v", got.CreatedAt(), want.CreatedAt())
	}
}

func linkIDs(links []freebusylink.FreeBusyLink) []uuid.UUID {
	ids := make([]uuid.UUID, len(links))
	for i, l := range links {
		ids[i] = l.ID()
	}
	return ids
}

func countFreeBusyLinks(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM free_busy_links WHERE id = $1", id,
	).Scan(&n); err != nil {
		t.Fatalf("count free_busy_links: %v", err)
	}
	return n
}

func TestFreeBusyLinkRepository_Create_PersistsAllFields(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	// created_at is set explicitly in the past so a fallback to the DB's
	// DEFAULT NOW() would fail the comparison.
	createdAt := time.Date(2026, time.December, 20, 10, 30, 15, 0, time.UTC)
	want := newTestFreeBusyLink(t, u.ID(), "fbl-create", createdAt.Add(30*24*time.Hour), createdAt)

	saved := createFreeBusyLink(t, want)
	assertSameFreeBusyLink(t, saved, want)

	found, err := newFreeBusyLinkRepo().FindByTokenHash(context.Background(), want.TokenHash())
	if err != nil {
		t.Fatalf("FindByTokenHash: %v", err)
	}
	assertSameFreeBusyLink(t, found, want)
}

func TestFreeBusyLinkRepository_Create_FailsOutsideTransaction(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := time.Now().UTC().Truncate(time.Second)
	l := newTestFreeBusyLink(t, u.ID(), "fbl-no-tx", now.Add(time.Hour), now)

	if _, err := newFreeBusyLinkRepo().Create(context.Background(), l); err == nil {
		t.Fatal("expected an error outside a transaction")
	}
	if n := countFreeBusyLinks(t, l.ID()); n != 0 {
		t.Errorf("rows after failed Create: got %d, want 0", n)
	}
}

func TestFreeBusyLinkRepository_ListActiveByUser_ReturnsUnexpiredNewestFirst(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	other := createTestUser(t)
	now := time.Date(2026, time.December, 25, 12, 0, 0, 0, time.UTC)

	older := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-older", now.Add(time.Hour), now.Add(-2*time.Hour)))
	newer := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-newer", now.Add(time.Second), now.Add(-time.Hour)))
	// Expiring exactly at now counts as expired (SPEC-015).
	createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-expires-now", now, now.Add(-30*time.Minute)))
	createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-expired", now.Add(-time.Second), now.Add(-3*time.Hour)))
	createFreeBusyLink(t, newTestFreeBusyLink(t, other.ID(), "fbl-other", now.Add(time.Hour), now.Add(-time.Minute)))

	got, err := newFreeBusyLinkRepo().ListActiveByUser(context.Background(), u.ID(), now)
	if err != nil {
		t.Fatalf("ListActiveByUser: %v", err)
	}
	ids := linkIDs(got)
	want := []uuid.UUID{newer.ID(), older.ID()}
	if len(ids) != len(want) || ids[0] != want[0] || ids[1] != want[1] {
		t.Fatalf("IDs: got %v, want %v", ids, want)
	}
	assertSameFreeBusyLink(t, got[0], newer)
}

// The list must use the caller's now, not the DB's NOW(): a link that expired
// in the real past is still listed when now is earlier.
func TestFreeBusyLinkRepository_ListActiveByUser_UsesGivenNow(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	past := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-past", past.Add(time.Hour), past))

	got, err := newFreeBusyLinkRepo().ListActiveByUser(context.Background(), u.ID(), past)
	if err != nil {
		t.Fatalf("ListActiveByUser: %v", err)
	}
	if ids := linkIDs(got); len(ids) != 1 || ids[0] != l.ID() {
		t.Fatalf("IDs: got %v, want [%v]", ids, l.ID())
	}
}

func TestFreeBusyLinkRepository_ListActiveByUser_EmptyReturnsNoLinks(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)

	got, err := newFreeBusyLinkRepo().ListActiveByUser(context.Background(), u.ID(), time.Now())
	if err != nil {
		t.Fatalf("ListActiveByUser: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d links, want 0", len(got))
	}
}

func TestFreeBusyLinkRepository_DeleteByUser_DeletesOwnLink(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := time.Now().UTC().Truncate(time.Second)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-delete", now.Add(time.Hour), now))

	inTx(t, func(ctx context.Context) error {
		return newFreeBusyLinkRepo().DeleteByUser(ctx, l.ID(), u.ID())
	})

	if n := countFreeBusyLinks(t, l.ID()); n != 0 {
		t.Errorf("rows after delete: got %d, want 0", n)
	}
}

func TestFreeBusyLinkRepository_DeleteByUser_OtherUsersLinkIsNotFound(t *testing.T) {
	setupTest(t)
	owner := createTestUser(t)
	other := createTestUser(t)
	now := time.Now().UTC().Truncate(time.Second)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, owner.ID(), "fbl-not-mine", now.Add(time.Hour), now))

	err := runTx(func(ctx context.Context) error {
		return newFreeBusyLinkRepo().DeleteByUser(ctx, l.ID(), other.ID())
	})
	if !errors.Is(err, freebusylink.ErrFreeBusyLinkNotFound) {
		t.Fatalf("DeleteByUser: got %v, want ErrFreeBusyLinkNotFound", err)
	}
	if n := countFreeBusyLinks(t, l.ID()); n != 1 {
		t.Errorf("rows after rejected delete: got %d, want 1", n)
	}
}

func TestFreeBusyLinkRepository_DeleteByUser_MissingLinkIsNotFound(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)

	err := runTx(func(ctx context.Context) error {
		return newFreeBusyLinkRepo().DeleteByUser(ctx, uuid.New(), u.ID())
	})
	if !errors.Is(err, freebusylink.ErrFreeBusyLinkNotFound) {
		t.Fatalf("DeleteByUser: got %v, want ErrFreeBusyLinkNotFound", err)
	}
}

func TestFreeBusyLinkRepository_DeleteByUser_FailsOutsideTransaction(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := time.Now().UTC().Truncate(time.Second)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-delete-no-tx", now.Add(time.Hour), now))

	if err := newFreeBusyLinkRepo().DeleteByUser(context.Background(), l.ID(), u.ID()); err == nil {
		t.Fatal("expected an error outside a transaction")
	}
	if n := countFreeBusyLinks(t, l.ID()); n != 1 {
		t.Errorf("rows after failed delete: got %d, want 1", n)
	}
}

func TestFreeBusyLinkRepository_FindByTokenHash_ReturnsExpiredLink(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	past := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-find-expired", past.Add(time.Hour), past))

	got, err := newFreeBusyLinkRepo().FindByTokenHash(context.Background(), l.TokenHash())
	if err != nil {
		t.Fatalf("FindByTokenHash: %v", err)
	}
	if got.ID() != l.ID() {
		t.Fatalf("ID: got %v, want %v", got.ID(), l.ID())
	}
}

func TestFreeBusyLinkRepository_FindByTokenHash_UnknownHashIsNotFound(t *testing.T) {
	setupTest(t)

	_, err := newFreeBusyLinkRepo().FindByTokenHash(context.Background(), freebusylink.NewToken("fbl-unknown").Hash())
	if !errors.Is(err, freebusylink.ErrFreeBusyLinkNotFound) {
		t.Fatalf("FindByTokenHash: got %v, want ErrFreeBusyLinkNotFound", err)
	}
}

// Account deletion removes the user's links (SPEC-014, SPEC-015).
func TestFreeBusyLinkRepository_UserDeletionCascadesToLinks(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := time.Now().UTC().Truncate(time.Second)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-cascade", now.Add(time.Hour), now))

	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID()); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	if n := countFreeBusyLinks(t, l.ID()); n != 0 {
		t.Errorf("rows after user deletion: got %d, want 0", n)
	}
}

// freeBusyLinkRow holds the columns the check constraints cover.
type freeBusyLinkRow struct {
	note        string
	startDate   string
	endDate     string
	weekdayMask int
	startMinute int
	endMinute   int
	timezone    string
}

// validFreeBusyLinkRow sits on every boundary the constraints allow, so each
// failing case below differs from an accepted row by one value.
func validFreeBusyLinkRow() freeBusyLinkRow {
	return freeBusyLinkRow{
		note:        "",
		startDate:   "2027-01-01",
		endDate:     "2027-03-01", // 60 days including both ends
		weekdayMask: 127,
		startMinute: 0,
		endMinute:   1440,
		timezone:    "Asia/Tokyo",
	}
}

func insertFreeBusyLinkRow(userID uuid.UUID, r freeBusyLinkRow) error {
	_, err := testPool.Exec(context.Background(),
		`INSERT INTO free_busy_links
		   (user_id, token_hash, recipient_note, start_date, end_date, weekday_mask,
		    start_minute, end_minute, timezone, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW() + INTERVAL '1 day')`,
		userID, uuid.NewString(), r.note, r.startDate, r.endDate, r.weekdayMask,
		r.startMinute, r.endMinute, r.timezone,
	)
	return err
}

func TestFreeBusyLinksTable_CheckConstraints(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)

	accepted := []struct {
		name   string
		modify func(*freeBusyLinkRow)
	}{
		{"boundaries", func(*freeBusyLinkRow) {}},
		{"note of 50 characters", func(r *freeBusyLinkRow) { r.note = strings.Repeat("\u00e9", 50) }},
		{"timezone of 100 characters", func(r *freeBusyLinkRow) { r.timezone = strings.Repeat("a", 100) }},
		{"one-day period", func(r *freeBusyLinkRow) { r.endDate = r.startDate }},
	}
	for _, tc := range accepted {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			r := validFreeBusyLinkRow()
			tc.modify(&r)
			if err := insertFreeBusyLinkRow(u.ID(), r); err != nil {
				t.Fatalf("insert rejected: %v", err)
			}
		})
	}

	rejected := []struct {
		name   string
		modify func(*freeBusyLinkRow)
	}{
		{"end before start", func(r *freeBusyLinkRow) { r.endDate = "2026-12-31" }},
		{"period of 61 days", func(r *freeBusyLinkRow) { r.endDate = "2027-03-02" }},
		{"no weekday", func(r *freeBusyLinkRow) { r.weekdayMask = 0 }},
		{"weekday mask over 127", func(r *freeBusyLinkRow) { r.weekdayMask = 128 }},
		{"negative start minute", func(r *freeBusyLinkRow) { r.startMinute = -30 }},
		{"end minute over 1440", func(r *freeBusyLinkRow) { r.endMinute = 1470 }},
		{"start not before end", func(r *freeBusyLinkRow) { r.startMinute, r.endMinute = 600, 600 }},
		{"start not on 30 minutes", func(r *freeBusyLinkRow) { r.startMinute = 15 }},
		{"end not on 30 minutes", func(r *freeBusyLinkRow) { r.endMinute = 1425 }},
		// char_length counts code points, so a multi-byte note is limited by
		// characters rather than bytes (SPEC-015).
		{"note of 51 characters", func(r *freeBusyLinkRow) { r.note = strings.Repeat("\u00e9", 51) }},
		{"empty timezone", func(r *freeBusyLinkRow) { r.timezone = "" }},
		{"timezone of 101 characters", func(r *freeBusyLinkRow) { r.timezone = strings.Repeat("a", 101) }},
	}
	for _, tc := range rejected {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			r := validFreeBusyLinkRow()
			tc.modify(&r)
			var pgErr *pgconn.PgError
			err := insertFreeBusyLinkRow(u.ID(), r)
			if !errors.As(err, &pgErr) || pgErr.Code != checkViolationCode {
				t.Fatalf("insert: got %v, want a check constraint violation", err)
			}
		})
	}
}

// checkViolationCode is PostgreSQL's SQLSTATE for check_violation.
const checkViolationCode = "23514"
