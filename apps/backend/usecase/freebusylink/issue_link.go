package freebusylink

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type IssueLinkInput struct {
	RecipientNote string
	StartDate     freebusylink.LocalDate
	EndDate       freebusylink.LocalDate
	// Weekdays are numbered 1 (Monday) to 7 (Sunday), as in the API.
	Weekdays    []int
	StartMinute int
	EndMinute   int
	Timezone    string
	ExpiresAt   time.Time
}

// IssueLinkResult carries the plain token, which is never stored and so is
// available only here (ADR-028).
type IssueLinkResult struct {
	Link  freebusylink.FreeBusyLink
	Token freebusylink.Token
}

type IssueLinkCommand struct {
	repo      freebusylink.Repository
	txManager usecase.TransactionManager
	clock     usecase.Clock
}

func NewIssueLinkCommand(
	r freebusylink.Repository, tx usecase.TransactionManager, c usecase.Clock,
) *IssueLinkCommand {
	return &IssueLinkCommand{repo: r, txManager: tx, clock: c}
}

// Execute returns a *domain.ValidationError with every error the input has.
// It reads the clock once so "today", the expiry checks and CreatedAt all
// agree (SPEC-015).
func (c *IssueLinkCommand) Execute(
	ctx context.Context, userID uuid.UUID, in IssueLinkInput,
) (*IssueLinkResult, error) {
	now := c.clock.Now()
	// freebusylink.Issue takes the hash, so the token is generated before the
	// checks, unlike the order SPEC-015 lists; the result is the same.
	token, err := freebusylink.GenerateToken()
	if err != nil {
		return nil, fmt.Errorf("generate free busy link token: %w", err)
	}
	link, err := freebusylink.Issue(freebusylink.IssueParams{
		ID:            uuid.New(),
		UserID:        userID,
		TokenHash:     token.Hash(),
		RecipientNote: in.RecipientNote,
		StartDate:     in.StartDate,
		EndDate:       in.EndDate,
		Weekdays:      in.Weekdays,
		StartMinute:   in.StartMinute,
		EndMinute:     in.EndMinute,
		Timezone:      in.Timezone,
		ExpiresAt:     in.ExpiresAt,
		Now:           now,
	})
	if err != nil {
		return nil, toIssueValidationError(err)
	}

	var created freebusylink.FreeBusyLink
	if err := c.txManager.RunInTx(ctx, func(ctx context.Context) error {
		created, err = c.repo.Create(ctx, link)
		return err
	}); err != nil {
		return nil, fmt.Errorf("create free busy link: %w", err)
	}
	return &IssueLinkResult{Link: created, Token: token}, nil
}

// issueErrorFields names the request field of each issuance error. The screen
// places the messages by code (SPEC-015), so the field only has to point at
// the closest input.
const (
	fieldRecipientNote = "recipientNote"
	fieldStartDate     = "startDate"
	fieldEndDate       = "endDate"
	fieldWeekdays      = "weekdays"
	fieldStartMinute   = "startMinute"
	fieldExpiresAt     = "expiresAt"
	fieldTimezone      = "timezone"
)

var issueErrorFields = []struct {
	err   error
	field string
}{
	{freebusylink.ErrFreeBusyLinkNoteTooLong, fieldRecipientNote},
	{freebusylink.ErrFreeBusyLinkStartDatePast, fieldStartDate},
	{freebusylink.ErrFreeBusyLinkEndBeforeStart, fieldEndDate},
	{freebusylink.ErrFreeBusyLinkPeriodTooLong, fieldEndDate},
	{freebusylink.ErrFreeBusyLinkNoWeekdaySelected, fieldWeekdays},
	{freebusylink.ErrFreeBusyLinkWeekdaysInvalid, fieldWeekdays},
	{freebusylink.ErrFreeBusyLinkNoMatchingDay, fieldWeekdays},
	{freebusylink.ErrFreeBusyLinkTimeWindowInvalid, fieldStartMinute},
	{freebusylink.ErrFreeBusyLinkNoFutureWindow, fieldStartMinute},
	{freebusylink.ErrFreeBusyLinkExpiresAtNotInFuture, fieldExpiresAt},
	{freebusylink.ErrFreeBusyLinkExpiresAtAfterPeriod, fieldExpiresAt},
	{freebusylink.ErrFreeBusyLinkTimezoneInvalid, fieldTimezone},
}

func toIssueValidationError(err error) error {
	ie, ok := errors.AsType[*freebusylink.IssueError](err)
	if !ok {
		return fmt.Errorf("issue free busy link: %w", err)
	}
	details := make([]domain.ValidationDetail, 0, len(ie.Errors()))
	for _, e := range ie.Errors() {
		d, ok := issueValidationDetail(e)
		if !ok {
			return fmt.Errorf("issue free busy link: unmapped error: %w", e)
		}
		details = append(details, d)
	}
	return &domain.ValidationError{Details: details}
}

func issueValidationDetail(err error) (domain.ValidationDetail, bool) {
	de, ok := errors.AsType[*domain.DomainError](err)
	if !ok {
		return domain.ValidationDetail{}, false
	}
	for _, f := range issueErrorFields {
		if errors.Is(err, f.err) {
			return domain.ValidationDetail{Field: f.field, Code: de.Code(), Message: de.Message()}, true
		}
	}
	return domain.ValidationDetail{}, false
}
