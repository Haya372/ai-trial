package occurrencetarget_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/event"
	eventmock "github.com/Haya372/ai-trial/backend/domain/event/generated"
	rs "github.com/Haya372/ai-trial/backend/domain/recurringeventseries"
	rsmock "github.com/Haya372/ai-trial/backend/domain/recurringeventseries/generated"
	"github.com/Haya372/ai-trial/backend/domain/service/occurrencetarget"
	"github.com/Haya372/ai-trial/backend/domain/service/ownedevent"
)

var errDB = errors.New("db error")

type fixture struct {
	repo       *eventmock.MockRepository
	seriesRepo *rsmock.MockRepository
	locker     *occurrencetarget.Locker
	userID     uuid.UUID
	eventID    uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	repo := eventmock.NewMockRepository(ctrl)
	seriesRepo := rsmock.NewMockRepository(ctrl)
	return &fixture{
		repo:       repo,
		seriesRepo: seriesRepo,
		locker: occurrencetarget.NewLocker(
			ownedevent.NewFinder(repo, slog.New(slog.DiscardHandler)), seriesRepo,
		),
		userID:  uuid.New(),
		eventID: uuid.New(),
	}
}

func (f *fixture) oneOff(t *testing.T) event.Event {
	t.Helper()
	start := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	ev, err := event.New(f.eventID, f.userID, "Meeting", "", start, start.Add(time.Hour), "", "")
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func (f *fixture) newSeries(t *testing.T) rs.RecurringEventSeries {
	t.Helper()
	p, err := rs.NewRecurrencePattern("weekly", nil)
	if err != nil {
		t.Fatal(err)
	}
	tz, err := rs.NewSeriesTimezone("UTC")
	if err != nil {
		t.Fatal(err)
	}
	end, err := rs.RestoreCountEnd(3)
	if err != nil {
		t.Fatal(err)
	}
	s, err := rs.New(uuid.New(), f.userID, rs.RecurrenceRule{Pattern: p, End: end, Timezone: tz}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLocker_Lock_OneOff_ReturnsLockedEventWithoutSeries(t *testing.T) {
	f := newFixture(t)
	ev := f.oneOff(t)
	gomock.InOrder(
		f.repo.EXPECT().FindByID(gomock.Any(), f.eventID).Return(ev, nil),
		f.repo.EXPECT().FindByIDForUpdate(gomock.Any(), f.eventID).Return(ev, nil),
	)

	got, series, err := f.locker.Lock(context.Background(), f.eventID, f.userID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID() != f.eventID {
		t.Errorf("event: got %v, want %v", got.ID(), f.eventID)
	}
	if series != nil {
		t.Errorf("series: got %v, want nil", series.ID())
	}
}

// The series row is locked before the event row: "future" and "all" lock the
// series and then its occurrences, so the other order could deadlock.
func TestLocker_Lock_Occurrence_LocksSeriesBeforeEvent(t *testing.T) {
	f := newFixture(t)
	series := f.newSeries(t)
	occ := f.oneOff(t).WithSeriesID(series.ID())
	gomock.InOrder(
		f.repo.EXPECT().FindByID(gomock.Any(), f.eventID).Return(occ, nil),
		f.seriesRepo.EXPECT().FindByIDForUpdate(gomock.Any(), series.ID()).Return(series, nil),
		f.repo.EXPECT().FindByIDForUpdate(gomock.Any(), f.eventID).Return(occ, nil),
	)

	got, gotSeries, err := f.locker.Lock(context.Background(), f.eventID, f.userID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID() != f.eventID {
		t.Errorf("event: got %v, want %v", got.ID(), f.eventID)
	}
	if gotSeries == nil || gotSeries.ID() != series.ID() {
		t.Errorf("series: got %v, want %v", gotSeries, series.ID())
	}
}

func TestLocker_Lock_DetachedBeforeEventLocked_ReturnsNoSeries(t *testing.T) {
	f := newFixture(t)
	series := f.newSeries(t)
	gomock.InOrder(
		f.repo.EXPECT().FindByID(gomock.Any(), f.eventID).Return(f.oneOff(t).WithSeriesID(series.ID()), nil),
		f.seriesRepo.EXPECT().FindByIDForUpdate(gomock.Any(), series.ID()).Return(nil, rs.ErrRecurringSeriesNotFound),
		f.repo.EXPECT().FindByIDForUpdate(gomock.Any(), f.eventID).Return(f.oneOff(t), nil),
	)

	_, gotSeries, err := f.locker.Lock(context.Background(), f.eventID, f.userID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotSeries != nil {
		t.Errorf("series: got %v, want nil", gotSeries.ID())
	}
}

func TestLocker_Lock_ConvertedBeforeEventLocked_LocksNewSeries(t *testing.T) {
	f := newFixture(t)
	series := f.newSeries(t)
	gomock.InOrder(
		f.repo.EXPECT().FindByID(gomock.Any(), f.eventID).Return(f.oneOff(t), nil),
		f.repo.EXPECT().FindByIDForUpdate(gomock.Any(), f.eventID).Return(f.oneOff(t).WithSeriesID(series.ID()), nil),
		f.seriesRepo.EXPECT().FindByIDForUpdate(gomock.Any(), series.ID()).Return(series, nil),
	)

	_, gotSeries, err := f.locker.Lock(context.Background(), f.eventID, f.userID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotSeries == nil || gotSeries.ID() != series.ID() {
		t.Errorf("series: got %v, want %v", gotSeries, series.ID())
	}
}

func TestLocker_Lock_LockedEventRefersToMissingSeries_ReturnsError(t *testing.T) {
	f := newFixture(t)
	series := f.newSeries(t)
	occ := f.oneOff(t).WithSeriesID(series.ID())
	gomock.InOrder(
		f.repo.EXPECT().FindByID(gomock.Any(), f.eventID).Return(occ, nil),
		f.seriesRepo.EXPECT().FindByIDForUpdate(gomock.Any(), series.ID()).Return(nil, rs.ErrRecurringSeriesNotFound),
		f.repo.EXPECT().FindByIDForUpdate(gomock.Any(), f.eventID).Return(occ, nil),
		f.seriesRepo.EXPECT().FindByIDForUpdate(gomock.Any(), series.ID()).Return(nil, rs.ErrRecurringSeriesNotFound),
	)

	_, _, err := f.locker.Lock(context.Background(), f.eventID, f.userID)
	if err == nil {
		t.Fatal("expected an error for an event referring to a missing series")
	}
	if errors.Is(err, rs.ErrRecurringSeriesNotFound) || errors.Is(err, event.ErrEventNotFound) {
		t.Errorf("inconsistent data must not be reported as a not-found error: %v", err)
	}
}

func TestLocker_Lock_NotOwner_ReturnsEventNotFound(t *testing.T) {
	f := newFixture(t)
	f.repo.EXPECT().FindByID(gomock.Any(), f.eventID).Return(f.oneOff(t), nil)

	_, _, err := f.locker.Lock(context.Background(), f.eventID, uuid.New())
	if !errors.Is(err, event.ErrEventNotFound) {
		t.Errorf("expected ErrEventNotFound, got %v", err)
	}
}

func TestLocker_Lock_SeriesLockFails_ReturnsError(t *testing.T) {
	f := newFixture(t)
	series := f.newSeries(t)
	f.repo.EXPECT().FindByID(gomock.Any(), f.eventID).Return(f.oneOff(t).WithSeriesID(series.ID()), nil)
	f.seriesRepo.EXPECT().FindByIDForUpdate(gomock.Any(), series.ID()).Return(nil, errDB)

	_, _, err := f.locker.Lock(context.Background(), f.eventID, f.userID)
	if !errors.Is(err, errDB) {
		t.Errorf("expected errDB, got %v", err)
	}
}
