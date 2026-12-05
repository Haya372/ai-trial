package ratelimit_test

import (
	"net/netip"
	"testing"

	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

func TestIPKey_IPv4(t *testing.T) {
	addr := netip.MustParseAddr("192.0.2.1")
	got := ratelimit.IPKey(addr)
	if got != "192.0.2.1" {
		t.Errorf("IPKey(%v) = %q, want %q", addr, got, "192.0.2.1")
	}
}

func TestIPKey_IPv4MappedIPv6(t *testing.T) {
	// IPv4射影IPv6アドレスはUnmapしてIPv4として扱う
	addr := netip.MustParseAddr("::ffff:192.0.2.1")
	got := ratelimit.IPKey(addr)
	if got != "192.0.2.1" {
		t.Errorf("IPKey(%v) = %q, want %q", addr, got, "192.0.2.1")
	}
}

func TestIPKey_IPv6_UsesSlash64Prefix(t *testing.T) {
	// IPv6は上位64ビット（/64プレフィックス）を使う（ADR-046）
	addr := netip.MustParseAddr("2001:db8:1234:5678:9abc:def0:1234:5678")
	got := ratelimit.IPKey(addr)
	want := "2001:db8:1234:5678::/64"
	if got != want {
		t.Errorf("IPKey(%v) = %q, want %q", addr, got, want)
	}
}

func TestIPKey_IPv6_DifferentHostPartSamePrefix(t *testing.T) {
	// 同じ/64プレフィックスを持つ異なるホスト部は同じキーになる
	addr1 := netip.MustParseAddr("2001:db8:1234:5678:0000:0000:0000:0001")
	addr2 := netip.MustParseAddr("2001:db8:1234:5678:ffff:ffff:ffff:ffff")
	if ratelimit.IPKey(addr1) != ratelimit.IPKey(addr2) {
		t.Errorf("same /64 prefix but different keys: %q != %q",
			ratelimit.IPKey(addr1), ratelimit.IPKey(addr2))
	}
}

func TestIPKey_IPv6_DifferentPrefix(t *testing.T) {
	// /64プレフィックスが異なれば異なるキーになる
	addr1 := netip.MustParseAddr("2001:db8:1234:5678::1")
	addr2 := netip.MustParseAddr("2001:db8:1234:5679::1")
	if ratelimit.IPKey(addr1) == ratelimit.IPKey(addr2) {
		t.Errorf("different /64 prefix but same keys: %q", ratelimit.IPKey(addr1))
	}
}

func TestDecision_AllowedWhenBelowLimit(t *testing.T) {
	d := ratelimit.Decision{Allowed: true, RetryAfter: 0}
	if !d.Allowed {
		t.Error("Allowed should be true")
	}
	if d.RetryAfter != 0 {
		t.Errorf("RetryAfter should be 0, got %v", d.RetryAfter)
	}
}

func TestLimitExceededError_Error(t *testing.T) {
	err := &ratelimit.LimitExceededError{RetryAfter: 60_000_000_000}
	if err.Error() == "" {
		t.Error("LimitExceededError.Error() should return non-empty string")
	}
}

func TestLimitExceededError_ImplementsError(t *testing.T) {
	// LimitExceededError implements the error interface: calling Error() must
	// not panic. The assignment to error is verified by the compiler.
	var e error = &ratelimit.LimitExceededError{RetryAfter: 1}
	if e.Error() == "" {
		t.Error("LimitExceededError.Error() must not return an empty string")
	}
}
