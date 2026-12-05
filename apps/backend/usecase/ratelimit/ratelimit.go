// Package ratelimit defines the port for per-IP rate limiting (ADR-045).
package ratelimit

//go:generate go tool mockgen -destination=generated/limiter.go -package=mock github.com/Haya372/ai-trial/backend/usecase/ratelimit Limiter

import (
	"context"
	"fmt"
	"net/netip"
	"time"
)

// Policy describes a single rate limit rule: its identifying name, the maximum
// number of events allowed in Window, and the duration of that window.
type Policy struct {
	Name   string
	Limit  int
	Window time.Duration
}

// Decision is the result of a Check call. When Allowed is true the caller may
// proceed; RetryAfter is 0. When Allowed is false the caller must wait
// RetryAfter before the next attempt is likely to succeed.
type Decision struct {
	Allowed    bool
	RetryAfter time.Duration
}

// LimitExceededError is returned by a use case when the rate limit for the
// given policy and key has been reached (ADR-045, decision 7).
type LimitExceededError struct {
	RetryAfter time.Duration
}

func (e *LimitExceededError) Error() string {
	return fmt.Sprintf("rate limit exceeded; retry after %s", e.RetryAfter)
}

// Limiter is the port that the infrastructure layer implements.
// Check reads the current count without recording; Record adds one event.
// Separating them lets a use case record only after the operation succeeds
// (SPEC-012: "count only saved authorizations"; ADR-045 decision 4).
type Limiter interface {
	// Check removes records older than the window, then returns whether the
	// count is still below the limit and, if not, when the caller may retry.
	// It does NOT add a new record.
	Check(ctx context.Context, policy Policy, key string, now time.Time) (Decision, error)

	// Record adds one event timestamped now and refreshes the key's TTL.
	Record(ctx context.Context, policy Policy, key string, now time.Time) error
}

// IPKey returns the rate-limit key for addr (ADR-046, decisions 3 and 4):
//   - IPv4-mapped IPv6 addresses are first unmapped to plain IPv4.
//   - IPv4 addresses are used as-is (string form).
//   - IPv6 addresses use the /64 prefix (top 64 bits), because a single
//     subscriber typically receives a /64 and could trivially rotate the
//     host part to bypass per-address limiting.
func IPKey(addr netip.Addr) string {
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	// IPv6: mask to /64
	prefix := netip.PrefixFrom(addr, 64).Masked()
	return prefix.String()
}
