//go:build integration

package repository_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
)

func listActiveFreeBusyLinks(t *testing.T, userID uuid.UUID, now time.Time) []freebusylinkuc.LinkReadModel {
	t.Helper()
	got, err := repository.NewFreeBusyLinkQueryRepository(testPool, testTracerProvider).
		ListActiveByUser(context.Background(), userID, now)
	if err != nil {
		t.Fatalf("ListActiveByUser: %v", err)
	}
	return got
}

func readModelIDs(links []freebusylinkuc.LinkReadModel) []uuid.UUID {
	ids := make([]uuid.UUID, len(links))
	for i, l := range links {
		ids[i] = l.ID
	}
	return ids
}

func TestFreeBusyLinkQueryRepository_ListActiveByUser_ReturnsUnexpiredNewestFirst(t *testing.T) {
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

	got := listActiveFreeBusyLinks(t, u.ID(), now)

	ids := readModelIDs(got)
	want := []uuid.UUID{newer.ID(), older.ID()}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("IDs: got %v, want %v", ids, want)
	}
}

func TestFreeBusyLinkQueryRepository_ListActiveByUser_MapsAllFields(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	now := time.Date(2026, time.December, 25, 12, 0, 0, 0, time.UTC)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-fields", now.Add(time.Hour), now.Add(-time.Hour)))

	got := listActiveFreeBusyLinks(t, u.ID(), now)

	if len(got) != 1 {
		t.Fatalf("got %d links, want 1", len(got))
	}
	want := freebusylinkuc.LinkReadModel{
		ID:            l.ID(),
		RecipientNote: "Sample Inc. Ms. Tanaka",
		StartDate:     l.StartDate(),
		EndDate:       l.EndDate(),
		Weekdays:      []int{1, 2, 3, 4, 5},
		StartMinute:   540,
		EndMinute:     1080,
		Timezone:      seriesTZ,
		ExpiresAt:     now.Add(time.Hour),
		CreatedAt:     now.Add(-time.Hour),
	}
	g := got[0]
	// Times are compared with Equal because pgx returns them in local time.
	if !g.ExpiresAt.Equal(want.ExpiresAt) || !g.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("times: got expiresAt=%v createdAt=%v, want %v %v", g.ExpiresAt, g.CreatedAt, want.ExpiresAt, want.CreatedAt)
	}
	g.ExpiresAt, g.CreatedAt = want.ExpiresAt, want.CreatedAt
	if !reflect.DeepEqual(g, want) {
		t.Errorf("link: got %+v, want %+v", g, want)
	}
}

// The list must use the caller's now, not the DB's NOW(): a link that expired
// in the real past is still listed when now is earlier.
func TestFreeBusyLinkQueryRepository_ListActiveByUser_UsesGivenNow(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	past := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-past", past.Add(time.Hour), past))

	got := listActiveFreeBusyLinks(t, u.ID(), past)

	if ids := readModelIDs(got); !reflect.DeepEqual(ids, []uuid.UUID{l.ID()}) {
		t.Fatalf("IDs: got %v, want [%v]", ids, l.ID())
	}
}

func TestFreeBusyLinkQueryRepository_ListActiveByUser_EmptyReturnsNoLinks(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)

	got := listActiveFreeBusyLinks(t, u.ID(), time.Now())

	if got == nil || len(got) != 0 {
		t.Fatalf("got %#v, want an empty non-nil slice", got)
	}
}

func newFreeBusyLinkViewQueryRepo() freebusylinkuc.ViewLinkQueryService {
	return repository.NewFreeBusyLinkViewQueryRepository(testPool, testTracerProvider)
}

// An expired link is still returned so the use case can answer 410 rather
// than 404 (SPEC-015).
func TestFreeBusyLinkViewQueryRepository_FindViewByTokenHash_ReturnsExpiredLinkWithPublisherName(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	createTestUser(t)
	past := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-view-expired", past.Add(time.Hour), past))

	got, err := newFreeBusyLinkViewQueryRepo().FindViewByTokenHash(context.Background(), l.TokenHash())
	if err != nil {
		t.Fatalf("FindViewByTokenHash: %v", err)
	}
	assertSameFreeBusyLink(t, got.Link, l)
	if got.PublisherDisplayName != u.DisplayName() {
		t.Errorf("PublisherDisplayName: got %q, want %q", got.PublisherDisplayName, u.DisplayName())
	}
}

func TestFreeBusyLinkViewQueryRepository_FindViewByTokenHash_UnknownHashIsNotFound(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-view-known", time.Now().Add(time.Hour), time.Now()))

	_, err := newFreeBusyLinkViewQueryRepo().FindViewByTokenHash(
		context.Background(), freebusylink.NewToken("fbl-view-unknown").Hash())
	if !errors.Is(err, freebusylink.ErrFreeBusyLinkNotFound) {
		t.Fatalf("FindViewByTokenHash: got %v, want ErrFreeBusyLinkNotFound", err)
	}
}

// A deleted publisher's links are gone with the account, so the link reads
// as missing (SPEC-015).
func TestFreeBusyLinkViewQueryRepository_FindViewByTokenHash_DeletedPublisherIsNotFound(t *testing.T) {
	setupTest(t)
	u := createTestUser(t)
	l := createFreeBusyLink(t, newTestFreeBusyLink(t, u.ID(), "fbl-view-deleted", time.Now().Add(time.Hour), time.Now()))
	if _, err := testPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID()); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	_, err := newFreeBusyLinkViewQueryRepo().FindViewByTokenHash(context.Background(), l.TokenHash())
	if !errors.Is(err, freebusylink.ErrFreeBusyLinkNotFound) {
		t.Fatalf("FindViewByTokenHash: got %v, want ErrFreeBusyLinkNotFound", err)
	}
}
