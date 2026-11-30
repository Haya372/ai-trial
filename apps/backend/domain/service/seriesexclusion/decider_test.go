package seriesexclusion_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	rs "github.com/Haya372/ai-trial/backend/domain/recurringeventseries"
	rsmock "github.com/Haya372/ai-trial/backend/domain/recurringeventseries/generated"
	"github.com/Haya372/ai-trial/backend/domain/service/seriesexclusion"
)

var (
	errDB    = errors.New("db error")
	occStart = time.Date(2026, 1, 12, 9, 0, 0, 0, time.UTC)
)

func newSeries(t *testing.T, excluded ...rs.ExcludedDate) rs.RecurringEventSeries {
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
	s, err := rs.New(uuid.New(), uuid.New(), rs.RecurrenceRule{Pattern: p, End: end, Timezone: tz}, excluded)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDecider_Decide_OccurrencesLeft_ReturnsSeriesWithDateExcluded(t *testing.T) {
	ctrl := gomock.NewController(t)
	seriesRepo := rsmock.NewMockRepository(ctrl)
	series := newSeries(t)
	seriesRepo.EXPECT().CountOccurrences(gomock.Any(), series.ID()).Return(2, nil)

	got, err := seriesexclusion.NewDecider(seriesRepo).Decide(context.Background(), series, occStart)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.DeleteSeries {
		t.Error("DeleteSeries: got true, want false")
	}
	want := []rs.ExcludedDate{rs.NewExcludedDate(series.LocalDateOf(occStart))}
	if got.Excluded == nil || len(got.Excluded.ExcludedDates()) != 1 || got.Excluded.ExcludedDates()[0] != want[0] {
		t.Errorf("Excluded: got %v, want excluded dates %v", got.Excluded, want)
	}
}

func TestDecider_Decide_NoOccurrenceLeft_DecidesToDeleteSeries(t *testing.T) {
	ctrl := gomock.NewController(t)
	seriesRepo := rsmock.NewMockRepository(ctrl)
	series := newSeries(t)
	seriesRepo.EXPECT().CountOccurrences(gomock.Any(), series.ID()).Return(0, nil)

	got, err := seriesexclusion.NewDecider(seriesRepo).Decide(context.Background(), series, occStart)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got.DeleteSeries {
		t.Error("DeleteSeries: got false, want true")
	}
}

func TestDecider_Decide_DateAlreadyExcluded_ReturnsError(t *testing.T) {
	ctrl := gomock.NewController(t)
	seriesRepo := rsmock.NewMockRepository(ctrl)
	series := newSeries(t)
	series = newSeries(t, rs.NewExcludedDate(series.LocalDateOf(occStart)))

	_, err := seriesexclusion.NewDecider(seriesRepo).Decide(context.Background(), series, occStart)
	if !errors.Is(err, rs.ErrRecurringExcludedDateDuplicated) {
		t.Errorf("expected ErrRecurringExcludedDateDuplicated, got %v", err)
	}
}

func TestDecider_Decide_CountFails_ReturnsError(t *testing.T) {
	ctrl := gomock.NewController(t)
	seriesRepo := rsmock.NewMockRepository(ctrl)
	series := newSeries(t)
	seriesRepo.EXPECT().CountOccurrences(gomock.Any(), series.ID()).Return(0, errDB)

	_, err := seriesexclusion.NewDecider(seriesRepo).Decide(context.Background(), series, occStart)
	if !errors.Is(err, errDB) {
		t.Errorf("expected errDB, got %v", err)
	}
}
