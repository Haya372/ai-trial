package freebusylink_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	fblmock "github.com/Haya372/ai-trial/backend/domain/freebusylink/generated"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

// testNow (2026-12-25 12:00 UTC) is 21:00 on Friday in Asia/Tokyo.
const testTimezone = "Asia/Tokyo"

const (
	fieldEndDate     = "endDate"
	fieldWeekdays    = "weekdays"
	fieldStartMinute = "startMinute"
	fieldExpiresAt   = "expiresAt"
)

func mustLocalDate(year int, month time.Month, day int) freebusylink.LocalDate {
	d, err := freebusylink.NewLocalDate(year, month, day)
	if err != nil {
		panic(err)
	}
	return d
}

// validIssueInput covers Monday to Friday of the next week, 9:00-18:00 in
// Tokyo, and expires at 0:00 of the day after the period.
func validIssueInput(t *testing.T) freebusylinkuc.IssueLinkInput {
	t.Helper()
	return freebusylinkuc.IssueLinkInput{
		RecipientNote: "  Sample Inc.  ",
		StartDate:     mustLocalDate(2026, time.December, 28),
		EndDate:       mustLocalDate(2027, time.January, 3),
		Weekdays:      []int{1, 2, 3, 4, 5},
		StartMinute:   540,
		EndMinute:     1080,
		Timezone:      testTimezone,
		ExpiresAt:     time.Date(2027, time.January, 3, 15, 0, 0, 0, time.UTC),
	}
}

func TestIssueLinkCommand_Execute_CreatesLinkInsideTransaction(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := fblmock.NewMockRepository(ctrl)
	userID := uuid.New()
	in := validIssueInput(t)

	var saved freebusylink.FreeBusyLink
	stored := struct{ freebusylink.FreeBusyLink }{}
	repo.EXPECT().Create(testutil.InTx{}, gomock.Any()).
		DoAndReturn(func(_ context.Context, l freebusylink.FreeBusyLink) (freebusylink.FreeBusyLink, error) {
			saved = l
			stored.FreeBusyLink = l
			return stored, nil
		})

	cmd := freebusylinkuc.NewIssueLinkCommand(repo, &testutil.MarkingTxManager{}, testutil.FixedClock{Time: testNow})
	got, err := cmd.Execute(context.Background(), userID, in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.Link != stored {
		t.Errorf("Link: got %v, want the link the repository returned", got.Link)
	}
	if got.Token.String() == "" {
		t.Fatal("Token is empty")
	}
	if saved.TokenHash() != got.Token.Hash() {
		t.Errorf("TokenHash: got %q, want the hash of the returned token %q",
			saved.TokenHash().String(), got.Token.Hash().String())
	}
	if saved.ID() == uuid.Nil {
		t.Error("ID is nil")
	}
	if saved.UserID() != userID {
		t.Errorf("UserID: got %v, want %v", saved.UserID(), userID)
	}
	if !saved.CreatedAt().Equal(testNow) {
		t.Errorf("CreatedAt: got %v, want the clock's now %v", saved.CreatedAt(), testNow)
	}
	if saved.RecipientNote().String() != "Sample Inc." {
		t.Errorf("RecipientNote: got %q, want %q", saved.RecipientNote().String(), "Sample Inc.")
	}
	if saved.StartDate() != in.StartDate || saved.EndDate() != in.EndDate {
		t.Errorf("period: got %s-%s, want %s-%s", saved.StartDate(), saved.EndDate(), in.StartDate, in.EndDate)
	}
	if !reflect.DeepEqual(saved.Weekdays().ISO(), in.Weekdays) {
		t.Errorf("Weekdays: got %v, want %v", saved.Weekdays().ISO(), in.Weekdays)
	}
	if saved.TimeWindow().StartMinute() != in.StartMinute || saved.TimeWindow().EndMinute() != in.EndMinute {
		t.Errorf("TimeWindow: got %d-%d, want %d-%d",
			saved.TimeWindow().StartMinute(), saved.TimeWindow().EndMinute(), in.StartMinute, in.EndMinute)
	}
	if saved.Timezone().Name() != in.Timezone {
		t.Errorf("Timezone: got %q, want %q", saved.Timezone().Name(), in.Timezone)
	}
	if !saved.ExpiresAt().Equal(in.ExpiresAt) {
		t.Errorf("ExpiresAt: got %v, want %v", saved.ExpiresAt(), in.ExpiresAt)
	}
}

func TestIssueLinkCommand_Execute_IssuesADifferentTokenEachTime(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := fblmock.NewMockRepository(ctrl)
	repo.EXPECT().Create(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, l freebusylink.FreeBusyLink) (freebusylink.FreeBusyLink, error) {
			return l, nil
		}).Times(2)

	cmd := freebusylinkuc.NewIssueLinkCommand(repo, &testutil.MarkingTxManager{}, testutil.FixedClock{Time: testNow})
	first, err := cmd.Execute(context.Background(), uuid.New(), validIssueInput(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	second, err := cmd.Execute(context.Background(), uuid.New(), validIssueInput(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.Token == second.Token {
		t.Errorf("both tokens are %q", first.Token.String())
	}
	if first.Link.ID() == second.Link.ID() {
		t.Errorf("both IDs are %v", first.Link.ID())
	}
}

func TestIssueLinkCommand_Execute_ReturnsValidationErrorWithField(t *testing.T) {
	tests := []struct {
		name      string
		modify    func(in *freebusylinkuc.IssueLinkInput)
		wantField string
		wantCode  string
	}{
		{
			name:      "note too long",
			modify:    func(in *freebusylinkuc.IssueLinkInput) { in.RecipientNote = strings.Repeat("あ", 51) },
			wantField: "recipientNote", wantCode: freebusylink.CodeFreeBusyLinkNoteTooLong,
		},
		{
			// Yesterday in Tokyo, which tells that the clock's now is used.
			name: "start date past",
			modify: func(in *freebusylinkuc.IssueLinkInput) {
				in.StartDate = mustLocalDate(2026, time.December, 24)
			},
			wantField: "startDate", wantCode: freebusylink.CodeFreeBusyLinkStartDatePast,
		},
		{
			name: "end before start",
			modify: func(in *freebusylinkuc.IssueLinkInput) {
				in.EndDate = mustLocalDate(2026, time.December, 27)
				in.ExpiresAt = time.Date(2026, time.December, 27, 15, 0, 0, 0, time.UTC)
			},
			wantField: fieldEndDate, wantCode: freebusylink.CodeFreeBusyLinkEndBeforeStart,
		},
		{
			name: "period too long",
			modify: func(in *freebusylinkuc.IssueLinkInput) {
				in.EndDate = mustLocalDate(2027, time.February, 26)
			},
			wantField: fieldEndDate, wantCode: freebusylink.CodeFreeBusyLinkPeriodTooLong,
		},
		{
			name:      "no weekday selected",
			modify:    func(in *freebusylinkuc.IssueLinkInput) { in.Weekdays = []int{} },
			wantField: fieldWeekdays, wantCode: freebusylink.CodeFreeBusyLinkNoWeekdaySelected,
		},
		{
			name:      "invalid weekdays",
			modify:    func(in *freebusylinkuc.IssueLinkInput) { in.Weekdays = []int{1, 1} },
			wantField: fieldWeekdays, wantCode: freebusylink.CodeFreeBusyLinkWeekdaysInvalid,
		},
		{
			name: "no matching day",
			modify: func(in *freebusylinkuc.IssueLinkInput) {
				in.EndDate = mustLocalDate(2026, time.December, 28)
				in.Weekdays = []int{2}
				in.ExpiresAt = time.Date(2026, time.December, 28, 15, 0, 0, 0, time.UTC)
			},
			wantField: fieldWeekdays, wantCode: freebusylink.CodeFreeBusyLinkNoMatchingDay,
		},
		{
			name: "invalid time window",
			modify: func(in *freebusylinkuc.IssueLinkInput) {
				in.StartMinute = 1080
				in.EndMinute = 540
			},
			wantField: fieldStartMinute, wantCode: freebusylink.CodeFreeBusyLinkTimeWindowInvalid,
		},
		{
			// Today (Friday) 9:00-18:00 in Tokyo ended before 21:00.
			name: "no future window",
			modify: func(in *freebusylinkuc.IssueLinkInput) {
				in.StartDate = mustLocalDate(2026, time.December, 25)
				in.EndDate = mustLocalDate(2026, time.December, 25)
				in.Weekdays = []int{5}
				in.ExpiresAt = time.Date(2026, time.December, 25, 15, 0, 0, 0, time.UTC)
			},
			wantField: fieldStartMinute, wantCode: freebusylink.CodeFreeBusyLinkNoFutureWindow,
		},
		{
			name:      "expires at not in future",
			modify:    func(in *freebusylinkuc.IssueLinkInput) { in.ExpiresAt = testNow },
			wantField: fieldExpiresAt, wantCode: freebusylink.CodeFreeBusyLinkExpiresAtNotInFuture,
		},
		{
			name:      "expires at after period",
			modify:    func(in *freebusylinkuc.IssueLinkInput) { in.ExpiresAt = in.ExpiresAt.Add(time.Minute) },
			wantField: fieldExpiresAt, wantCode: freebusylink.CodeFreeBusyLinkExpiresAtAfterPeriod,
		},
		{
			name:      "invalid timezone",
			modify:    func(in *freebusylinkuc.IssueLinkInput) { in.Timezone = "Local" },
			wantField: "timezone", wantCode: freebusylink.CodeFreeBusyLinkTimezoneInvalid,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := fblmock.NewMockRepository(ctrl)
			in := validIssueInput(t)
			tt.modify(&in)

			cmd := freebusylinkuc.NewIssueLinkCommand(repo, &testutil.MarkingTxManager{}, testutil.FixedClock{Time: testNow})
			_, err := cmd.Execute(context.Background(), uuid.New(), in)

			ve, ok := errors.AsType[*domain.ValidationError](err)
			if !ok {
				t.Fatalf("error: got %v, want *domain.ValidationError", err)
			}
			if len(ve.Details) != 1 {
				t.Fatalf("details: got %+v, want exactly one", ve.Details)
			}
			d := ve.Details[0]
			if d.Field != tt.wantField || d.Code != tt.wantCode {
				t.Errorf("detail: got {%s %s}, want {%s %s}", d.Field, d.Code, tt.wantField, tt.wantCode)
			}
			if d.Message == "" {
				t.Error("detail message is empty")
			}
		})
	}
}

func TestIssueLinkCommand_Execute_ReturnsEveryDetailAtOnce(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := fblmock.NewMockRepository(ctrl)
	in := validIssueInput(t)
	in.RecipientNote = strings.Repeat("a", 51)
	in.Weekdays = nil
	in.ExpiresAt = testNow

	cmd := freebusylinkuc.NewIssueLinkCommand(repo, &testutil.MarkingTxManager{}, testutil.FixedClock{Time: testNow})
	_, err := cmd.Execute(context.Background(), uuid.New(), in)

	ve, ok := errors.AsType[*domain.ValidationError](err)
	if !ok {
		t.Fatalf("error: got %v, want *domain.ValidationError", err)
	}
	got := make([]string, len(ve.Details))
	for i, d := range ve.Details {
		got[i] = d.Code
	}
	want := []string{
		freebusylink.CodeFreeBusyLinkNoteTooLong,
		freebusylink.CodeFreeBusyLinkNoWeekdaySelected,
		freebusylink.CodeFreeBusyLinkExpiresAtNotInFuture,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("codes: got %v, want %v", got, want)
	}
}

func TestIssueLinkCommand_Execute_WrapsRepositoryError(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := fblmock.NewMockRepository(ctrl)
	repo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil, errDBFailure)

	cmd := freebusylinkuc.NewIssueLinkCommand(repo, &testutil.MarkingTxManager{}, testutil.FixedClock{Time: testNow})
	_, err := cmd.Execute(context.Background(), uuid.New(), validIssueInput(t))

	if !errors.Is(err, errDBFailure) {
		t.Fatalf("error: got %v, want wrapping %v", err, errDBFailure)
	}
}
