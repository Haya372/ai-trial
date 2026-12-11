package session

import (
	"time"

	"github.com/google/uuid"
)

// ReauthenticationWindow is how long a successful reauthentication lasts
// (SPEC-014).
const ReauthenticationWindow = 10 * time.Minute

type Session interface {
	ID() uuid.UUID
	UserID() uuid.UUID
	ExpiresAt() time.Time
	IsExpired() bool
	// ReauthenticatedAt is nil until the session is reauthenticated.
	ReauthenticatedAt() *time.Time
	MarkReauthenticated(now time.Time) Session
	// IsReauthenticated treats exactly ReauthenticationWindow after the
	// reauthentication as expired (SPEC-014).
	IsReauthenticated(now time.Time) bool
	// ReauthenticatedUntil is nil unless IsReauthenticated(now).
	ReauthenticatedUntil(now time.Time) *time.Time
}

type sessionEntity struct {
	id                uuid.UUID
	userID            uuid.UUID
	expiresAt         time.Time
	reauthenticatedAt *time.Time
}

func New(id, userID uuid.UUID, expiresAt time.Time) Session {
	return &sessionEntity{id: id, userID: userID, expiresAt: expiresAt}
}

type RestoreParams struct {
	ID                uuid.UUID
	UserID            uuid.UUID
	ExpiresAt         time.Time
	ReauthenticatedAt *time.Time
}

func Restore(p RestoreParams) Session {
	return &sessionEntity{
		id:                p.ID,
		userID:            p.UserID,
		expiresAt:         p.ExpiresAt,
		reauthenticatedAt: copyTime(p.ReauthenticatedAt),
	}
}

func (s *sessionEntity) ID() uuid.UUID        { return s.id }
func (s *sessionEntity) UserID() uuid.UUID    { return s.userID }
func (s *sessionEntity) ExpiresAt() time.Time { return s.expiresAt }
func (s *sessionEntity) IsExpired() bool      { return time.Now().After(s.expiresAt) }

func (s *sessionEntity) ReauthenticatedAt() *time.Time { return copyTime(s.reauthenticatedAt) }

func (s *sessionEntity) MarkReauthenticated(now time.Time) Session {
	c := *s
	c.reauthenticatedAt = &now
	return &c
}

func (s *sessionEntity) IsReauthenticated(now time.Time) bool {
	return s.reauthenticatedAt != nil && s.reauthenticatedAt.Add(ReauthenticationWindow).After(now)
}

func (s *sessionEntity) ReauthenticatedUntil(now time.Time) *time.Time {
	if !s.IsReauthenticated(now) {
		return nil
	}
	until := s.reauthenticatedAt.Add(ReauthenticationWindow)
	return &until
}

const lifetime = 30 * 24 * time.Hour

// ExpiresAt returns when a session issued at issuedAt expires.
func ExpiresAt(issuedAt time.Time) time.Time {
	return issuedAt.Add(lifetime)
}

func copyTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}
