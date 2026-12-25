package freebusylink

import "github.com/Haya372/ai-trial/backend/domain"

const CodeLocalDateInvalid = "INVALID_FORMAT"

const (
	CodeFreeBusyLinkNotFound = "FREE_BUSY_LINK_NOT_FOUND"
	CodeFreeBusyLinkExpired  = "FREE_BUSY_LINK_EXPIRED"
)

// The issuance codes double as details[].code of POST /free-busy-links
// (SPEC-015).
const (
	CodeFreeBusyLinkNoteTooLong          = "NOTE_TOO_LONG"
	CodeFreeBusyLinkStartDatePast        = "START_DATE_PAST"
	CodeFreeBusyLinkEndBeforeStart       = "END_BEFORE_START"
	CodeFreeBusyLinkPeriodTooLong        = "PERIOD_TOO_LONG"
	CodeFreeBusyLinkNoMatchingDay        = "NO_MATCHING_DAY"
	CodeFreeBusyLinkNoFutureWindow       = "NO_FUTURE_WINDOW"
	CodeFreeBusyLinkNoWeekdaySelected    = "NO_WEEKDAY_SELECTED"
	CodeFreeBusyLinkWeekdaysInvalid      = "INVALID_WEEKDAYS"
	CodeFreeBusyLinkTimeWindowInvalid    = "INVALID_TIME_WINDOW"
	CodeFreeBusyLinkExpiresAtNotInFuture = "EXPIRES_AT_NOT_IN_FUTURE"
	CodeFreeBusyLinkExpiresAtAfterPeriod = "EXPIRES_AT_AFTER_PERIOD"
	CodeFreeBusyLinkTimezoneInvalid      = "INVALID_TIMEZONE"
)

var (
	ErrLocalDateInvalid = domain.NewDomainError(CodeLocalDateInvalid, "Date does not exist in the calendar")

	// ErrFreeBusyLinkNotFound also covers another user's link, so the
	// response never reveals whether someone else's link exists.
	ErrFreeBusyLinkNotFound = domain.NewDomainError(
		CodeFreeBusyLinkNotFound, "Free/busy link not found")
	ErrFreeBusyLinkExpired = domain.NewDomainError(
		CodeFreeBusyLinkExpired, "Free/busy link has expired")

	ErrFreeBusyLinkNoteTooLong = domain.NewDomainError(
		CodeFreeBusyLinkNoteTooLong, "Recipient note must be at most 50 characters")
	ErrFreeBusyLinkStartDatePast = domain.NewDomainError(
		CodeFreeBusyLinkStartDatePast, "Start date must be today or later")
	ErrFreeBusyLinkEndBeforeStart = domain.NewDomainError(
		CodeFreeBusyLinkEndBeforeStart, "End date must be on or after the start date")
	ErrFreeBusyLinkPeriodTooLong = domain.NewDomainError(
		CodeFreeBusyLinkPeriodTooLong, "Period must be at most 60 days")
	ErrFreeBusyLinkNoMatchingDay = domain.NewDomainError(
		CodeFreeBusyLinkNoMatchingDay, "No time matches the period, weekdays and time window")
	ErrFreeBusyLinkNoFutureWindow = domain.NewDomainError(
		CodeFreeBusyLinkNoFutureWindow, "No time in the period and time window is in the future and before the expiry")
	ErrFreeBusyLinkNoWeekdaySelected = domain.NewDomainError(
		CodeFreeBusyLinkNoWeekdaySelected, "At least one weekday must be selected")
	ErrFreeBusyLinkWeekdaysInvalid = domain.NewDomainError(
		CodeFreeBusyLinkWeekdaysInvalid, "Weekdays must be distinct values from 1 to 7")
	ErrFreeBusyLinkTimeWindowInvalid = domain.NewDomainError(
		CodeFreeBusyLinkTimeWindowInvalid,
		"Time window must be in 30-minute steps from 0:00 to 24:00 and end after it starts")
	ErrFreeBusyLinkExpiresAtNotInFuture = domain.NewDomainError(
		CodeFreeBusyLinkExpiresAtNotInFuture, "Expiry must be in the future")
	ErrFreeBusyLinkExpiresAtAfterPeriod = domain.NewDomainError(
		CodeFreeBusyLinkExpiresAtAfterPeriod, "Expiry must be no later than 0:00 of the day after the end date")
	ErrFreeBusyLinkTimezoneInvalid = domain.NewDomainError(
		CodeFreeBusyLinkTimezoneInvalid, "Timezone must be an IANA time zone name")
)
