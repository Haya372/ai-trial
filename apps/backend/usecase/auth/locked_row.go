package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

// LockedRowVerdict is what the users row read with FOR UPDATE allows, for a
// password that was compared before the lock (SPEC-011).
type LockedRowVerdict int

const (
	// LockedRowAccepted means the comparison result decides the attempt.
	LockedRowAccepted LockedRowVerdict = iota
	// LockedRowLocked rejects the attempt without changing the account.
	LockedRowLocked
	// LockedRowPasswordChanged rejects the attempt without changing the
	// account: a password reset committed after the comparison, so its
	// result says nothing about the new password.
	LockedRowPasswordChanged
)

// JudgeLockedRow is shared by the login and the SSO link so that both apply
// the same rules to the locked row (SPEC-011, SPEC-012).
func JudgeLockedRow(current, compared user.User, now time.Time) LockedRowVerdict {
	if current.IsLocked(now) {
		return LockedRowLocked
	}
	if current.PasswordHash() != compared.PasswordHash() {
		return LockedRowPasswordChanged
	}
	return LockedRowAccepted
}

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
