package auth_test

import "errors"

const (
	testEmail    = "test@example.com"
	testPassword = "SecurePass1!"
)

var errDBFailure = errors.New("db error")

// Case names shared by the command tests, which goconst requires as
// constants.
const (
	caseFailuresCounted       = "failures counted"
	caseUserDeletedBeforeLock = "user deleted before the row lock"
	caseRowLockFails          = "row lock fails"
	caseCountingFailureFails  = "counting the failure fails"
	caseRequestingEmailFails  = "requesting the email fails"
	caseCheckingSessionFails  = "checking the session fails"
	caseNeverReauthenticated  = "never reauthenticated"
	caseExpiredExactlyNow     = "expired exactly now"
)
