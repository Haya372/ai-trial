package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

// SessionStarter finishes a successful password check: it clears the counted
// failures and starts a session. Call it inside the transaction that holds
// the users row lock.
type SessionStarter struct {
	userRepo    user.Repository
	sessionRepo session.Repository
}

func NewSessionStarter(ur user.Repository, sr session.Repository) *SessionStarter {
	return &SessionStarter{userRepo: ur, sessionRepo: sr}
}

func (s *SessionStarter) Start(ctx context.Context, current user.User, now time.Time) (*AuthOutput, error) {
	// A clean account skips the UPDATE.
	if current.FailedLoginCount() != 0 || current.LockedUntil() != nil {
		if err := s.userRepo.Update(ctx, current.ClearLoginFailures()); err != nil {
			return nil, fmt.Errorf("clear login failures: %w", err)
		}
	}
	token, err := session.GenerateToken()
	if err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}
	// Only the token's hash is stored (ADR-033).
	if _, err := s.sessionRepo.Create(ctx, current.ID(), token.Hash(), session.ExpiresAt(now)); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	return &AuthOutput{User: current, SessionToken: token}, nil
}
