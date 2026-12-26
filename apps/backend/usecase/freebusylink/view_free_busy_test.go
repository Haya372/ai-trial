package freebusylink_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

type stubViewLinkQueryService struct {
	findView func(ctx context.Context, hash freebusylink.TokenHash) (freebusylinkuc.ViewLinkReadModel, error)
}

func (s *stubViewLinkQueryService) FindViewByTokenHash(
	ctx context.Context, hash freebusylink.TokenHash,
) (freebusylinkuc.ViewLinkReadModel, error) {
	return s.findView(ctx, hash)
}

type stubBusyQueryService struct {
	fn func(ctx context.Context, userID uuid.UUID, from, to time.Time) ([]freebusylink.Interval, error)
}

func (s *stubBusyQueryService) ListBusyIntervals(
	ctx context.Context, userID uuid.UUID, from, to time.Time,
) ([]freebusylink.Interval, error) {
	return s.fn(ctx, userID, from, to)
}

var unexpectedBusyCall = &stubBusyQueryService{
	fn: func(context.Context, uuid.UUID, time.Time, time.Time) ([]freebusylink.Interval, error) {
		panic("busy intervals must not be fetched")
	},
}

const (
	maskMonday           = 1
	maskTuesday          = 2
	viewDisplayName      = "Taro"
	viewTimezone         = "Asia/Tokyo"
	viewStartMinute      = 9 * 60
	viewEndMinute        = 18 * 60
	viewMondayAndTuesday = maskMonday | maskTuesday
)

func december(t *testing.T, day int) freebusylink.LocalDate {
	t.Helper()
	ld, err := freebusylink.NewLocalDate(2026, time.December, day)
	if err != nil {
		t.Fatalf("NewLocalDate: %v", err)
	}
	return ld
}

// viewLink is a link for 2026-12-28 (Mon) to 2026-12-29 (Tue), 9:00 to 18:00
// in Asia/Tokyo, which is 00:00Z to 09:00Z on each day.
func viewLink(t *testing.T, userID uuid.UUID, mask int, expiresAt time.Time) freebusylink.FreeBusyLink {
	t.Helper()
	l, err := freebusylink.Restore(freebusylink.RestoreParams{
		ID:          uuid.New(),
		UserID:      userID,
		TokenHash:   freebusylink.NewTokenHash("hash"),
		StartDate:   december(t, 28),
		EndDate:     december(t, 29),
		WeekdayMask: mask,
		StartMinute: viewStartMinute,
		EndMinute:   viewEndMinute,
		Timezone:    viewTimezone,
		ExpiresAt:   expiresAt,
		CreatedAt:   testNow,
	})
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	return l
}

func viewQueryService(l freebusylink.FreeBusyLink) *stubViewLinkQueryService {
	return &stubViewLinkQueryService{
		findView: func(context.Context, freebusylink.TokenHash) (freebusylinkuc.ViewLinkReadModel, error) {
			return freebusylinkuc.ViewLinkReadModel{Link: l, PublisherDisplayName: viewDisplayName}, nil
		},
	}
}

func utc(day, hour, minute int) time.Time {
	return time.Date(2026, time.December, day, hour, minute, 0, 0, time.UTC)
}

func TestViewFreeBusyQuery_Execute_ReturnsSlotsOfPublisherEventsInWindows(t *testing.T) {
	publisherID := uuid.New()
	token := freebusylink.NewToken("plain-token")
	l := viewLink(t, publisherID, viewMondayAndTuesday, utc(30, 0, 0))
	qs := &stubViewLinkQueryService{
		findView: func(_ context.Context, hash freebusylink.TokenHash) (freebusylinkuc.ViewLinkReadModel, error) {
			if hash != token.Hash() {
				t.Errorf("hash: got %v, want %v", hash, token.Hash())
			}
			return freebusylinkuc.ViewLinkReadModel{Link: l, PublisherDisplayName: viewDisplayName}, nil
		},
	}
	busy := &stubBusyQueryService{
		fn: func(_ context.Context, userID uuid.UUID, from, to time.Time) ([]freebusylink.Interval, error) {
			if userID != publisherID {
				t.Errorf("userID: got %v, want %v", userID, publisherID)
			}
			if !from.Equal(utc(28, 0, 0)) || !to.Equal(utc(29, 9, 0)) {
				t.Errorf("range: got [%v, %v), want [%v, %v)", from, to, utc(28, 0, 0), utc(29, 9, 0))
			}
			return []freebusylink.Interval{{StartAt: utc(28, 1, 0), EndAt: utc(28, 2, 0)}}, nil
		},
	}

	got, err := freebusylinkuc.NewViewFreeBusyQuery(qs, busy, testutil.FixedClock{Time: testNow}).
		Execute(context.Background(), token)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := freebusylinkuc.ViewFreeBusyOutput{
		PublisherDisplayName: viewDisplayName,
		Timezone:             viewTimezone,
		StartMinute:          viewStartMinute,
		EndMinute:            viewEndMinute,
		Days: []freebusylink.DaySlots{
			{Date: december(t, 28), Slots: []freebusylink.Slot{
				{StartAt: utc(28, 0, 0), EndAt: utc(28, 1, 0), Status: freebusylink.SlotFree},
				{StartAt: utc(28, 1, 0), EndAt: utc(28, 2, 0), Status: freebusylink.SlotBusy},
				{StartAt: utc(28, 2, 0), EndAt: utc(28, 9, 0), Status: freebusylink.SlotFree},
			}},
			{Date: december(t, 29), Slots: []freebusylink.Slot{
				{StartAt: utc(29, 0, 0), EndAt: utc(29, 9, 0), Status: freebusylink.SlotFree},
			}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("output:\n got %+v\nwant %+v", got, want)
	}
}

func TestViewFreeBusyQuery_Execute_StartsSlotsAtClockNowRoundedUp(t *testing.T) {
	now := time.Date(2026, time.December, 28, 3, 15, 30, 0, time.UTC)
	busy := &stubBusyQueryService{
		fn: func(context.Context, uuid.UUID, time.Time, time.Time) ([]freebusylink.Interval, error) {
			return nil, nil
		},
	}

	got, err := freebusylinkuc.NewViewFreeBusyQuery(
		viewQueryService(viewLink(t, uuid.New(), maskMonday, utc(30, 0, 0))), busy, testutil.FixedClock{Time: now},
	).Execute(context.Background(), freebusylink.NewToken("plain-token"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Days) != 1 || len(got.Days[0].Slots) != 1 || !got.Days[0].Slots[0].StartAt.Equal(utc(28, 3, 16)) {
		t.Errorf("days: got %+v, want one slot starting at %v", got.Days, utc(28, 3, 16))
	}
}

// SPEC-015 fetches events from the first window's start (processing step 6),
// even after that window has begun.
func TestViewFreeBusyQuery_Execute_FetchesEventsFromFirstWindowStartAfterItBegan(t *testing.T) {
	now := time.Date(2026, time.December, 28, 3, 15, 30, 0, time.UTC)
	busy := &stubBusyQueryService{
		fn: func(_ context.Context, _ uuid.UUID, from, to time.Time) ([]freebusylink.Interval, error) {
			if !from.Equal(utc(28, 0, 0)) || !to.Equal(utc(29, 9, 0)) {
				t.Errorf("range: got [%v, %v), want [%v, %v)", from, to, utc(28, 0, 0), utc(29, 9, 0))
			}
			return nil, nil
		},
	}

	_, err := freebusylinkuc.NewViewFreeBusyQuery(
		viewQueryService(viewLink(t, uuid.New(), viewMondayAndTuesday, utc(30, 0, 0))),
		busy, testutil.FixedClock{Time: now},
	).Execute(context.Background(), freebusylink.NewToken("plain-token"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// SPEC-015 answers a link whose whole period is past with days: [], not
// null, while the link has not expired yet.
func TestViewFreeBusyQuery_Execute_AllWindowsEnded_ReturnsEmptyDays(t *testing.T) {
	busy := &stubBusyQueryService{
		fn: func(context.Context, uuid.UUID, time.Time, time.Time) ([]freebusylink.Interval, error) {
			return nil, nil
		},
	}

	got, err := freebusylinkuc.NewViewFreeBusyQuery(
		viewQueryService(viewLink(t, uuid.New(), viewMondayAndTuesday, utc(30, 0, 0))),
		busy, testutil.FixedClock{Time: utc(29, 9, 0)},
	).Execute(context.Background(), freebusylink.NewToken("plain-token"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Days == nil || len(got.Days) != 0 {
		t.Errorf("days: got %#v, want an empty non-nil slice", got.Days)
	}
}

func TestViewFreeBusyQuery_Execute_ExpiredAtClockNow_ReturnsExpired(t *testing.T) {
	q := freebusylinkuc.NewViewFreeBusyQuery(
		viewQueryService(viewLink(t, uuid.New(), maskMonday, testNow)),
		unexpectedBusyCall, testutil.FixedClock{Time: testNow},
	)

	_, err := q.Execute(context.Background(), freebusylink.NewToken("plain-token"))
	if !errors.Is(err, freebusylink.ErrFreeBusyLinkExpired) {
		t.Fatalf("error: got %v, want %v", err, freebusylink.ErrFreeBusyLinkExpired)
	}
}

func TestViewFreeBusyQuery_Execute_LinkNotFound_ReturnsNotFound(t *testing.T) {
	qs := &stubViewLinkQueryService{
		findView: func(context.Context, freebusylink.TokenHash) (freebusylinkuc.ViewLinkReadModel, error) {
			return freebusylinkuc.ViewLinkReadModel{}, freebusylink.ErrFreeBusyLinkNotFound
		},
	}

	_, err := freebusylinkuc.NewViewFreeBusyQuery(qs, unexpectedBusyCall, testutil.FixedClock{Time: testNow}).
		Execute(context.Background(), freebusylink.NewToken("plain-token"))
	if !errors.Is(err, freebusylink.ErrFreeBusyLinkNotFound) {
		t.Fatalf("error: got %v, want %v", err, freebusylink.ErrFreeBusyLinkNotFound)
	}
}

// A stored link can have no window, for example when no date of its period
// falls on its weekdays; the DB constraints don't rule that out.
func TestViewFreeBusyQuery_Execute_NoWindow_ReturnsEmptyDaysWithoutFetchingEvents(t *testing.T) {
	const maskWednesday = 4
	got, err := freebusylinkuc.NewViewFreeBusyQuery(
		viewQueryService(viewLink(t, uuid.New(), maskWednesday, utc(30, 0, 0))),
		unexpectedBusyCall, testutil.FixedClock{Time: testNow},
	).Execute(context.Background(), freebusylink.NewToken("plain-token"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Days == nil || len(got.Days) != 0 {
		t.Errorf("days: got %#v, want an empty non-nil slice", got.Days)
	}
	if got.PublisherDisplayName != viewDisplayName {
		t.Errorf("publisher: got %q, want %q", got.PublisherDisplayName, viewDisplayName)
	}
}

func TestViewFreeBusyQuery_Execute_WrapsBusyQueryError(t *testing.T) {
	busy := &stubBusyQueryService{
		fn: func(context.Context, uuid.UUID, time.Time, time.Time) ([]freebusylink.Interval, error) {
			return nil, errDBFailure
		},
	}

	_, err := freebusylinkuc.NewViewFreeBusyQuery(
		viewQueryService(viewLink(t, uuid.New(), maskMonday, utc(30, 0, 0))), busy, testutil.FixedClock{Time: testNow},
	).Execute(context.Background(), freebusylink.NewToken("plain-token"))
	if !errors.Is(err, errDBFailure) {
		t.Fatalf("error: got %v, want wrapping %v", err, errDBFailure)
	}
}
