package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
)

// ParseTrustedProxies parses a comma-separated list of CIDRs (or plain IP
// addresses without a prefix length) into a slice of netip.Prefix.
// A plain IP address is treated as a /32 (IPv4) or /128 (IPv6) prefix
// (ADR-046, decision 1). An empty string returns an empty slice without an
// error. Leading/trailing whitespace around each entry is trimmed.
func ParseTrustedProxies(s string) ([]netip.Prefix, error) {
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		pfx, err := parseTrustedProxy(p)
		if err != nil {
			return nil, err
		}
		prefixes = append(prefixes, pfx)
	}
	return prefixes, nil
}

// parseTrustedProxy parses one TRUSTED_PROXIES entry, a CIDR or a plain IP
// address, into the prefix compared against unmapped request addresses.
func parseTrustedProxy(entry string) (netip.Prefix, error) {
	if strings.Contains(entry, "/") {
		pfx, err := netip.ParsePrefix(entry)
		if err != nil {
			return netip.Prefix{}, err
		}
		return unmapPrefix(pfx)
	}
	addr, err := netip.ParseAddr(entry)
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap()
	bits := 32
	if addr.Is6() {
		bits = 128
	}
	return netip.PrefixFrom(addr, bits), nil
}

// errShortMappedPrefix reports an IPv4-mapped prefix shorter than /96.
var errShortMappedPrefix = errors.New("IPv4-mapped prefix must be /96 or longer")

// unmapPrefix rewrites an IPv4-mapped IPv6 prefix (::ffff:a.b.c.d/n, n >= 96)
// as the IPv4 prefix it covers. Request addresses are unmapped before the
// trust check, so a mapped prefix would otherwise never match them. A mapped
// prefix shorter than /96 has no IPv4 equivalent and would silently match
// nothing, so it is rejected.
func unmapPrefix(p netip.Prefix) (netip.Prefix, error) {
	const mappedPrefixBits = 96
	if !p.Addr().Is4In6() {
		return p, nil
	}
	if p.Bits() < mappedPrefixBits {
		return netip.Prefix{}, fmt.Errorf("%s: %w", p, errShortMappedPrefix)
	}
	return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-mappedPrefixBits), nil
}

// ClientIP returns a middleware that determines the client IP address
// according to ADR-046 (decisions 2–5) and stores it in the request context
// as a netip.Addr. Use ClientIPFrom to retrieve it.
//
// Algorithm (ADR-046, decision 2):
//  1. Parse RemoteAddr. If RemoteAddr is not a trusted proxy, use it directly.
//  2. If RemoteAddr is trusted, scan all X-Forwarded-For values right-to-left,
//     skipping trusted addresses until the first untrusted one is found.
//  3. If a non-IP token is encountered during the scan, fall back to RemoteAddr.
//  4. If all entries are trusted (or there is no X-Forwarded-For header), use
//     the leftmost value; if the header is absent, use RemoteAddr.
//
// If RemoteAddr cannot be parsed, the middleware calls next without storing
// anything in the context.
func ClientIP(trusted []netip.Prefix) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			addr, ok := parseRemoteAddr(r.RemoteAddr)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}

			clientAddr := resolveClientIP(addr, r.Header.Values("X-Forwarded-For"), trusted)
			ctx := context.WithValue(r.Context(), ctxkey.ClientIP, clientAddr)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// ClientIPFrom retrieves the client IP address set by the ClientIP middleware.
func ClientIPFrom(ctx context.Context) (netip.Addr, bool) {
	v, ok := ctx.Value(ctxkey.ClientIP).(netip.Addr)
	return v, ok
}

// parseRemoteAddr parses host:port or host from RemoteAddr, unmaps IPv4-mapped
// IPv6, and returns the resulting address.
func parseRemoteAddr(remoteAddr string) (netip.Addr, bool) {
	var host string
	// RemoteAddr is host:port when it has a port; plain host otherwise.
	if addrPort, err := netip.ParseAddrPort(remoteAddr); err == nil {
		host = addrPort.Addr().String()
	} else if addr, err := netip.ParseAddr(remoteAddr); err == nil {
		host = addr.String()
	} else {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

// isTrusted reports whether addr is covered by any of the trusted prefixes.
func isTrusted(addr netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// resolveClientIP implements the ADR-046 decision 2 algorithm.
func resolveClientIP(remoteAddr netip.Addr, xffHeaders []string, trusted []netip.Prefix) netip.Addr {
	if !isTrusted(remoteAddr, trusted) {
		return remoteAddr
	}

	// Build a flat slice of all XFF tokens in appearance order.
	var entries []string
	for _, h := range xffHeaders {
		for part := range strings.SplitSeq(h, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				entries = append(entries, part)
			}
		}
	}

	if len(entries) == 0 {
		// No X-Forwarded-For header; fall back to RemoteAddr (decision 2.4).
		return remoteAddr
	}

	// Scan right-to-left, skipping trusted addresses until we find the first
	// untrusted one (decision 2.2). If a non-IP token is encountered, fall
	// back to RemoteAddr (decision 2.3).
	for _, entry := range slices.Backward(entries) {
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			// Unparseable token: fall back to RemoteAddr.
			return remoteAddr
		}
		addr = addr.Unmap()
		if !isTrusted(addr, trusted) {
			return addr
		}
	}

	// All entries are trusted: use the leftmost one (decision 2.4).
	// At this point entries[0] is a valid IP because we parsed all entries
	// above and returned early on parse errors.
	addr, err := netip.ParseAddr(entries[0])
	if err != nil {
		return remoteAddr
	}
	return addr.Unmap()
}
