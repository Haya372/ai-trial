package session

import (
	"fmt"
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
	IssuedVia() IssuedVia
}

type sessionEntity struct {
	id                uuid.UUID
	userID            uuid.UUID
	expiresAt         time.Time
	reauthenticatedAt *time.Time
	issuedVia         IssuedVia
}

func New(id, userID uuid.UUID, expiresAt time.Time, issuedVia IssuedVia) (Session, error) {
	if _, err := NewIssuedVia(string(issuedVia)); err != nil {
		return nil, err
	}
	return &sessionEntity{id: id, userID: userID, expiresAt: expiresAt, issuedVia: issuedVia}, nil
}

type RestoreParams struct {
	ID                uuid.UUID
	UserID            uuid.UUID
	ExpiresAt         time.Time
	ReauthenticatedAt *time.Time
	IssuedVia         IssuedVia
}

func Restore(p RestoreParams) (Session, error) {
	if _, err := NewIssuedVia(string(p.IssuedVia)); err != nil {
		return nil, fmt.Errorf("restore session %s: %w", p.ID, err)
	}
	return &sessionEntity{
		id:                p.ID,
		userID:            p.UserID,
		expiresAt:         p.ExpiresAt,
		reauthenticatedAt: copyTime(p.ReauthenticatedAt),
		issuedVia:         p.IssuedVia,
	}, nil
}

func (s *sessionEntity) ID() uuid.UUID        { return s.id }
func (s *sessionEntity) UserID() uuid.UUID    { return s.userID }
func (s *sessionEntity) ExpiresAt() time.Time { return s.expiresAt }
func (s *sessionEntity) IsExpired() bool      { return time.Now().After(s.expiresAt) }

func (s *sessionEntity) IssuedVia() IssuedVia { return s.issuedVia }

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
