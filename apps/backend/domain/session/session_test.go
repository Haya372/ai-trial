package session_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/session"
)

func TestNewSession_returnsAccessibleFields(t *testing.T) {
	id := uuid.New()
	userID := uuid.New()
	expiresAt := time.Now().Add(24 * time.Hour).Truncate(time.Second)

	s, err := session.New(id, userID, expiresAt, session.IssuedViaSSO)
	if err != nil {
		t.Fatalf("New error = %v", err)
	}

	if s.ID() != id {
		t.Errorf("ID() = %v, want %v", s.ID(), id)
	}
	if s.UserID() != userID {
		t.Errorf("UserID() = %v, want %v", s.UserID(), userID)
	}
	if !s.ExpiresAt().Equal(expiresAt) {
		t.Errorf("ExpiresAt() = %v, want %v", s.ExpiresAt(), expiresAt)
	}
	if s.IssuedVia() != session.IssuedViaSSO {
		t.Errorf("IssuedVia() = %q, want %q", s.IssuedVia(), session.IssuedViaSSO)
	}
}

func newSession(t *testing.T, id, userID uuid.UUID, expiresAt time.Time) session.Session {
	t.Helper()
	s, err := session.New(id, userID, expiresAt, session.IssuedViaPassword)
	if err != nil {
		t.Fatalf("New error = %v", err)
	}
	return s
}

const unknownIssuedVia = "magic_link"

func TestNew_rejectsUnknownIssuedVia(t *testing.T) {
	for _, v := range []session.IssuedVia{"", unknownIssuedVia, "Password"} {
		t.Run(string(v), func(t *testing.T) {
			s, err := session.New(uuid.New(), uuid.New(), time.Now().Add(time.Hour), v)
			if err == nil {
				t.Fatalf("New(%q) = %v, want error", v, s)
			}
		})
	}
}

func TestRestore_rejectsUnknownIssuedVia(t *testing.T) {
	for _, v := range []session.IssuedVia{"", unknownIssuedVia, "SSO"} {
		t.Run(string(v), func(t *testing.T) {
			s, err := session.Restore(session.RestoreParams{
				ID: uuid.New(), UserID: uuid.New(), ExpiresAt: time.Now().Add(time.Hour), IssuedVia: v,
			})
			if err == nil {
				t.Fatalf("Restore(%q) = %v, want error", v, s)
			}
		})
	}
}

func TestNewIssuedVia(t *testing.T) {
	cases := []struct {
		in      string
		want    session.IssuedVia
		wantErr bool
	}{
		{"password", session.IssuedViaPassword, false},
		{"sso", session.IssuedViaSSO, false},
		{"", "", true},
		{unknownIssuedVia, "", true},
		{"SSO", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := session.NewIssuedVia(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("NewIssuedVia(%q) error = %v, wantErr %v", tc.in, err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("NewIssuedVia(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSession_IsExpired_notExpired(t *testing.T) {
	s := newSession(t, uuid.New(), uuid.New(), time.Now().Add(time.Hour))
	if s.IsExpired() {
		t.Error("IsExpired() = true, want false for future expiry")
	}
}

func TestSession_IsExpired_expired(t *testing.T) {
	s := newSession(t, uuid.New(), uuid.New(), time.Now().Add(-time.Second))
	if !s.IsExpired() {
		t.Error("IsExpired() = false, want true for past expiry")
	}
}

func TestExpiresAt_isThirtyDaysAfterIssue(t *testing.T) {
	issuedAt := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)

	got := session.ExpiresAt(issuedAt)

	want := time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

var reauthTestNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func TestNewSession_isNotReauthenticated(t *testing.T) {
	s := newSession(t, uuid.New(), uuid.New(), session.ExpiresAt(reauthTestNow))

	if s.ReauthenticatedAt() != nil {
		t.Errorf("ReauthenticatedAt() = %v, want nil", s.ReauthenticatedAt())
	}
	if s.IsReauthenticated(reauthTestNow) {
		t.Error("IsReauthenticated() = true, want false for a session never reauthenticated")
	}
}

func TestRestore_returnsStoredValues(t *testing.T) {
	id := uuid.New()
	userID := uuid.New()
	expiresAt := session.ExpiresAt(reauthTestNow)
	reauthenticatedAt := reauthTestNow.Add(-time.Minute)

	s, err := session.Restore(session.RestoreParams{
		ID:                id,
		UserID:            userID,
		ExpiresAt:         expiresAt,
		ReauthenticatedAt: &reauthenticatedAt,
		IssuedVia:         session.IssuedViaSSO,
	})
	if err != nil {
		t.Fatalf("Restore error = %v", err)
	}

	if s.ID() != id || s.UserID() != userID || !s.ExpiresAt().Equal(expiresAt) {
		t.Errorf("got id=%v userID=%v expiresAt=%v", s.ID(), s.UserID(), s.ExpiresAt())
	}
	if got := s.ReauthenticatedAt(); got == nil || !got.Equal(reauthenticatedAt) {
		t.Errorf("ReauthenticatedAt() = %v, want %v", got, reauthenticatedAt)
	}
	if got := s.IssuedVia(); got != session.IssuedViaSSO {
		t.Errorf("IssuedVia() = %q, want %q", got, session.IssuedViaSSO)
	}
}

func TestRestore_copiesReauthenticatedAt(t *testing.T) {
	reauthenticatedAt := reauthTestNow
	s, err := session.Restore(session.RestoreParams{
		ID: uuid.New(), UserID: uuid.New(), ExpiresAt: session.ExpiresAt(reauthTestNow),
		ReauthenticatedAt: &reauthenticatedAt, IssuedVia: session.IssuedViaPassword,
	})
	if err != nil {
		t.Fatalf("Restore error = %v", err)
	}

	reauthenticatedAt = reauthTestNow.Add(-time.Hour)
	*s.ReauthenticatedAt() = reauthTestNow.Add(-time.Hour)

	if got := s.ReauthenticatedAt(); !got.Equal(reauthTestNow) {
		t.Errorf("ReauthenticatedAt() = %v, want %v", got, reauthTestNow)
	}
}

func TestMarkReauthenticated_setsTimeAndLeavesReceiverUnchanged(t *testing.T) {
	s := newSession(t, uuid.New(), uuid.New(), session.ExpiresAt(reauthTestNow))

	marked := s.MarkReauthenticated(reauthTestNow)

	if got := marked.ReauthenticatedAt(); got == nil || !got.Equal(reauthTestNow) {
		t.Errorf("ReauthenticatedAt() = %v, want %v", got, reauthTestNow)
	}
	if marked.ID() != s.ID() || marked.UserID() != s.UserID() || !marked.ExpiresAt().Equal(s.ExpiresAt()) ||
		marked.IssuedVia() != s.IssuedVia() {
		t.Errorf("other fields changed: id=%v userID=%v expiresAt=%v issuedVia=%q",
			marked.ID(), marked.UserID(), marked.ExpiresAt(), marked.IssuedVia())
	}
	if s.ReauthenticatedAt() != nil {
		t.Errorf("receiver changed: ReauthenticatedAt() = %v", s.ReauthenticatedAt())
	}
}

func TestIsReauthenticated(t *testing.T) {
	s := newSession(t, uuid.New(), uuid.New(), session.ExpiresAt(reauthTestNow)).
		MarkReauthenticated(reauthTestNow)

	cases := []struct {
		name string
		now  time.Time
		want bool
	}{
		{"just reauthenticated", reauthTestNow, true},
		{"one nanosecond before ten minutes", reauthTestNow.Add(10*time.Minute - time.Nanosecond), true},
		{"exactly ten minutes", reauthTestNow.Add(10 * time.Minute), false},
		{"after ten minutes", reauthTestNow.Add(10*time.Minute + time.Second), false},
		{"one nanosecond before the window ends", reauthTestNow.Add(session.ReauthenticationWindow - time.Nanosecond), true},
		{"exactly when the window ends", reauthTestNow.Add(session.ReauthenticationWindow), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.IsReauthenticated(tc.now); got != tc.want {
				t.Errorf("IsReauthenticated(%v) = %v, want %v", tc.now, got, tc.want)
			}
		})
	}
}

func TestReauthenticatedUntil(t *testing.T) {
	notReauthenticated := newSession(t, uuid.New(), uuid.New(), session.ExpiresAt(reauthTestNow))
	reauthenticated := notReauthenticated.MarkReauthenticated(reauthTestNow)
	end := reauthTestNow.Add(session.ReauthenticationWindow)

	cases := []struct {
		name string
		s    session.Session
		now  time.Time
		want *time.Time
	}{
		{"not reauthenticated", notReauthenticated, reauthTestNow, nil},
		{"just reauthenticated", reauthenticated, reauthTestNow, &end},
		{"one nanosecond before the window ends", reauthenticated, end.Add(-time.Nanosecond), &end},
		{"exactly when the window ends", reauthenticated, end, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.s.ReauthenticatedUntil(tc.now)
			if (got == nil) != (tc.want == nil) || (got != nil && !got.Equal(*tc.want)) {
				t.Errorf("ReauthenticatedUntil(%v) = %v, want %v", tc.now, got, tc.want)
			}
		})
	}
}
