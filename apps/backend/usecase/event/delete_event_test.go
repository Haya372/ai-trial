package event_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domainevent "github.com/Haya372/ai-trial/backend/domain/event"
	rs "github.com/Haya372/ai-trial/backend/domain/recurringeventseries"
	eventuc "github.com/Haya372/ai-trial/backend/usecase/event"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

func (f *scopeFixture) deleteCommand() *eventuc.DeleteEventCommand {
	return eventuc.NewDeleteEventCommand(f.repo, f.seriesRepo, &testutil.StubTxManager{}, testLogger)
}

// deleteInput omits the scope when scope is "".
func (f *scopeFixture) deleteInput(scope string) eventuc.DeleteEventInput {
	in := eventuc.DeleteEventInput{ID: f.eventID}
	if scope != "" {
		in.Scope = &scope
	}
	return in
}

func TestDeleteEventCommand_Execute_OneOff_DeletesEvent(t *testing.T) {
	for _, scope := range []string{"", scopeSingle} {
		t.Run("scope="+scope, func(t *testing.T) {
			f := newScopeFixture(t)
			expectLockTarget(f.repo, f.oneOff(t, secondOccStart))
			f.repo.EXPECT().Delete(gomock.Any(), f.eventID).Return(nil)

			if err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(scope)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestDeleteEventCommand_Execute_PastEvent_AllowsDelete(t *testing.T) {
	f := newScopeFixture(t)
	expectLockTarget(f.repo, f.oneOff(t, time.Now().Add(-48*time.Hour)))
	f.repo.EXPECT().Delete(gomock.Any(), f.eventID).Return(nil)

	if err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput("")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteEventCommand_Execute_EventNotFound_ReturnsEventNotFoundError(t *testing.T) {
	f := newScopeFixture(t)
	f.repo.EXPECT().FindByID(gomock.Any(), f.eventID).Return(nil, domainevent.ErrEventNotFound)

	err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(scopeSingle))
	if !errors.Is(err, domainevent.ErrEventNotFound) {
		t.Errorf("expected ErrEventNotFound, got %v", err)
	}
}

func TestDeleteEventCommand_Execute_NotOwner_ReturnsEventNotFoundError(t *testing.T) {
	f := newScopeFixture(t)
	f.repo.EXPECT().FindByID(gomock.Any(), f.eventID).Return(f.oneOff(t, secondOccStart), nil)

	// Ownership mismatches are reported the same way as a missing event to
	// avoid leaking event existence to non-owners.
	err := f.deleteCommand().Execute(context.Background(), uuid.New(), f.deleteInput(""))
	if !errors.Is(err, domainevent.ErrEventNotFound) {
		t.Errorf("expected ErrEventNotFound, got %v", err)
	}
}

func TestDeleteEventCommand_Execute_RepoDeleteError_ReturnsError(t *testing.T) {
	f := newScopeFixture(t)
	expectLockTarget(f.repo, f.oneOff(t, secondOccStart))
	f.repo.EXPECT().Delete(gomock.Any(), f.eventID).Return(errDBFailure)

	err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(""))
	if !errors.Is(err, errDBFailure) {
		t.Fatalf("expected the repository error, got %v", err)
	}
}

func TestDeleteEventCommand_Execute_InvalidScope_ReturnsInvalidFormat(t *testing.T) {
	f := newScopeFixture(t)

	// Checked before the transaction: no repository call is expected.
	err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput("weekly"))
	assertValidationDetail(t, err, fieldScope, codeInvalidFormat)
}

func TestDeleteEventCommand_Execute_InvalidScopeValues_ReturnInvalidFormat(t *testing.T) {
	// "" is ?scope=, and the handler joins repeated values with commas.
	for _, scope := range []string{"", "single,all"} {
		t.Run("scope="+scope, func(t *testing.T) {
			f := newScopeFixture(t)
			in := eventuc.DeleteEventInput{ID: f.eventID, Scope: &scope}

			// Checked before the transaction: no repository call is expected.
			err := f.deleteCommand().Execute(context.Background(), f.userID, in)
			assertValidationDetail(t, err, fieldScope, codeInvalidFormat)
		})
	}
}

func TestDeleteEventCommand_Execute_OneOff_FutureOrAll_ReturnsNotInSeries(t *testing.T) {
	for _, scope := range []string{scopeFuture, scopeAll} {
		t.Run(scope, func(t *testing.T) {
			f := newScopeFixture(t)
			expectLockTarget(f.repo, f.oneOff(t, secondOccStart))

			err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(scope))
			assertValidationDetail(t, err, fieldScope, codeNotInSeries)
		})
	}
}

func TestDeleteEventCommand_Execute_Occurrence_ScopeOmitted_ReturnsRequired(t *testing.T) {
	f := newScopeFixture(t)
	series := newSeries(t, f.userID, weeklyCount(t, 3))
	f.expectLockOccurrence(f.occurrence(t, series), series)

	err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(""))
	assertValidationDetail(t, err, fieldScope, codeRequired)
}

func TestDeleteEventCommand_Execute_Single_DeletesAndExcludesTheDate(t *testing.T) {
	f := newScopeFixture(t)
	series := newSeries(t, f.userID, weeklyCount(t, 3))
	f.expectLockOccurrence(f.occurrence(t, series), series)
	gomock.InOrder(
		f.repo.EXPECT().Delete(gomock.Any(), f.eventID).Return(nil),
		f.seriesRepo.EXPECT().CountOccurrences(gomock.Any(), series.ID()).Return(2, nil),
		f.seriesRepo.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, s rs.RecurringEventSeries) error {
				got := excludedDateStrings(s)
				if want := rs.LocalDateOf(secondOccStart).String(); len(got) != 1 || got[0] != want {
					t.Errorf("excluded dates: got %v, want [%s]", got, want)
				}
				assertCount(t, s, 3)
				return nil
			},
		),
	)

	if err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(scopeSingle)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteEventCommand_Execute_Single_LastOccurrence_DeletesSeries(t *testing.T) {
	f := newScopeFixture(t)
	series := newSeries(t, f.userID, weeklyCount(t, 3))
	f.expectLockOccurrence(f.occurrence(t, series), series)
	gomock.InOrder(
		f.repo.EXPECT().Delete(gomock.Any(), f.eventID).Return(nil),
		f.seriesRepo.EXPECT().CountOccurrences(gomock.Any(), series.ID()).Return(0, nil),
		f.seriesRepo.EXPECT().Delete(gomock.Any(), series.ID()).Return(nil),
	)

	if err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(scopeSingle)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteEventCommand_Execute_Future_EndsSeriesBeforeTheTarget(t *testing.T) {
	f := newScopeFixture(t)
	// Week 0 is excluded before the target and week 3 after it.
	series := seriesWith(t, f.userID, weeklyCount(t, 10), 0, 3)
	f.expectLockOccurrence(f.occurrence(t, series), series)
	gomock.InOrder(
		f.seriesRepo.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, s rs.RecurringEventSeries) error {
				assertUntil(t, s, secondOccStart.AddDate(0, 0, -1))
				got := excludedDateStrings(s)
				if want := rs.LocalDateOf(weekStart(0)).String(); len(got) != 1 || got[0] != want {
					t.Errorf("excluded dates: got %v, want [%s]", got, want)
				}
				return nil
			},
		),
		f.seriesRepo.EXPECT().DeleteOccurrencesFrom(gomock.Any(), series.ID(), secondOccStart).Return(nil),
		f.seriesRepo.EXPECT().CountOccurrences(gomock.Any(), series.ID()).Return(1, nil),
	)

	if err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(scopeFuture)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteEventCommand_Execute_Future_FirstOccurrence_DeletesSeries(t *testing.T) {
	f := newScopeFixture(t)
	series := newSeries(t, f.userID, weeklyCount(t, 3))
	f.expectLockOccurrence(f.occurrence(t, series), series)
	gomock.InOrder(
		f.seriesRepo.EXPECT().Update(gomock.Any(), gomock.Any()).Return(nil),
		f.seriesRepo.EXPECT().DeleteOccurrencesFrom(gomock.Any(), series.ID(), secondOccStart).Return(nil),
		// Nothing starts before the first occurrence, so none is left.
		f.seriesRepo.EXPECT().CountOccurrences(gomock.Any(), series.ID()).Return(0, nil),
		f.seriesRepo.EXPECT().Delete(gomock.Any(), series.ID()).Return(nil),
	)

	if err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(scopeFuture)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteEventCommand_Execute_All_DeletesSeries(t *testing.T) {
	f := newScopeFixture(t)
	series := newSeries(t, f.userID, weeklyCount(t, 3))
	f.expectLockOccurrence(f.occurrence(t, series), series)
	// The occurrences and excluded dates go with the series (ON DELETE CASCADE).
	f.seriesRepo.EXPECT().Delete(gomock.Any(), series.ID()).Return(nil)

	if err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(scopeAll)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteEventCommand_Execute_RunsInTransaction(t *testing.T) {
	f := newScopeFixture(t)
	series := newSeries(t, f.userID, weeklyCount(t, 3))
	f.expectLockOccurrence(f.occurrence(t, series), series)
	f.seriesRepo.EXPECT().Delete(gomock.Any(), series.ID()).DoAndReturn(
		func(ctx context.Context, _ uuid.UUID) error {
			if !inTx(ctx) {
				t.Error("expected the delete to run inside the transaction")
			}
			return nil
		},
	)

	cmd := eventuc.NewDeleteEventCommand(f.repo, f.seriesRepo, markingTxManager{}, testLogger)
	if err := cmd.Execute(context.Background(), f.userID, f.deleteInput(scopeAll)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteEventCommand_Execute_SeriesRepoError_ReturnsError(t *testing.T) {
	f := newScopeFixture(t)
	series := newSeries(t, f.userID, weeklyCount(t, 3))
	f.expectLockOccurrence(f.occurrence(t, series), series)
	f.seriesRepo.EXPECT().Delete(gomock.Any(), series.ID()).Return(errDBFailure)

	err := f.deleteCommand().Execute(context.Background(), f.userID, f.deleteInput(scopeAll))
	if !errors.Is(err, errDBFailure) {
		t.Fatalf("expected the repository error, got %v", err)
	}
}
