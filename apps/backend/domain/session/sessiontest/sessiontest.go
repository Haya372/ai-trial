// Package sessiontest builds sessions for tests outside the session package.
package sessiontest

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/session"
)

// New returns a password-issued session and fails the test if the
// constructor rejects it.
func New(tb testing.TB, id, userID uuid.UUID, expiresAt time.Time) session.Session {
	tb.Helper()
	s, err := session.New(id, userID, expiresAt, session.IssuedViaPassword)
	if err != nil {
		tb.Fatalf("session.New: %v", err)
	}
	return s
}
