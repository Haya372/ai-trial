package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/Haya372/ai-trial/backend/interface/middleware"
)

// parseTrustedProxiesOrFail calls ParseTrustedProxies and fails the test on
// error. It is used as a one-liner for the fixed "10.0.0.0/8" CIDR that
// appears in many sub-tests.
func parseTrustedProxiesOrFail(t *testing.T) []netip.Prefix {
	t.Helper()
	prefixes, err := middleware.ParseTrustedProxies(trustedProxyCIDR)
	if err != nil {
		t.Fatalf("ParseTrustedProxies(%q): %v", trustedProxyCIDR, err)
	}
	return prefixes
}

// --- ParseTrustedProxies ---

func TestParseTrustedProxies_Empty(t *testing.T) {
	prefixes, err := middleware.ParseTrustedProxies("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prefixes) != 0 {
		t.Errorf("expected empty slice, got %v", prefixes)
	}
}

func TestParseTrustedProxies_SingleCIDR(t *testing.T) {
	prefixes, err := middleware.ParseTrustedProxies("10.0.0.0/8")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prefixes) != 1 {
		t.Fatalf("expected 1 prefix, got %d", len(prefixes))
	}
	if prefixes[0].String() != "10.0.0.0/8" {
		t.Errorf("prefix = %v, want 10.0.0.0/8", prefixes[0])
	}
}

func TestParseTrustedProxies_MultipleWithSpaces(t *testing.T) {
	prefixes, err := middleware.ParseTrustedProxies("10.0.0.0/8 , 192.168.0.1 , ::1/128")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prefixes) != 3 {
		t.Fatalf("expected 3 prefixes, got %d", len(prefixes))
	}
}

func TestParseTrustedProxies_PlainIPv4TreatedAsSlash32(t *testing.T) {
	// CIDRなしのIPv4は /32 として扱う（ADR-046 decision 1）
	prefixes, err := middleware.ParseTrustedProxies("192.168.0.1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prefixes) != 1 {
		t.Fatalf("expected 1 prefix, got %d", len(prefixes))
	}
	want := netip.MustParseAddr("192.168.0.1")
	if !prefixes[0].Contains(want) {
		t.Errorf("prefix %v should contain %v", prefixes[0], want)
	}
	if prefixes[0].Bits() != 32 {
		t.Errorf("bits = %d, want 32", prefixes[0].Bits())
	}
}

func TestParseTrustedProxies_PlainIPv6TreatedAsSlash128(t *testing.T) {
	// CIDRなしのIPv6は /128 として扱う（ADR-046 decision 1）
	prefixes, err := middleware.ParseTrustedProxies("::1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prefixes) != 1 {
		t.Fatalf("expected 1 prefix, got %d", len(prefixes))
	}
	if prefixes[0].Bits() != 128 {
		t.Errorf("bits = %d, want 128", prefixes[0].Bits())
	}
}

func TestParseTrustedProxies_InvalidReturnsError(t *testing.T) {
	_, err := middleware.ParseTrustedProxies("not-an-ip")
	if err == nil {
		t.Error("expected error for invalid IP")
	}
}

// --- ClientIP middleware ---

const (
	clientIPv4         = "1.2.3.4"
	trustedProxyRemote = "10.0.0.1:1234"
	trustedProxyCIDR   = "10.0.0.0/8"
)

func TestClientIP_NoProxies_UsesRemoteAddr(t *testing.T) {
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = clientIPv4 + ":5678"

	mw := middleware.ClientIP(nil)
	var captured netip.Addr
	var ok bool
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured, ok = middleware.ClientIPFrom(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)

	if !ok {
		t.Fatal("ClientIPFrom returned ok=false")
	}
	if captured.String() != clientIPv4 {
		t.Errorf("ClientIP = %v, want %s", captured, clientIPv4)
	}
}

func TestClientIP_RemoteAddrNotProxy_IgnoresXForwardedFor(t *testing.T) {
	// RemoteAddrが信頼するプロキシでなければXFFヘッダを無視する（ADR-046 decision 2.1）
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = clientIPv4 + ":5678"
	req.Header.Set("X-Forwarded-For", "9.9.9.9")

	mw := middleware.ClientIP(parseTrustedProxiesOrFail(t))
	var captured netip.Addr
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured, _ = middleware.ClientIPFrom(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)

	if captured.String() != clientIPv4 {
		t.Errorf("ClientIP = %v, want %s (not the XFF value)", captured, clientIPv4)
	}
}

func TestClientIP_TrustedProxy_UsesXForwardedFor(t *testing.T) {
	// RemoteAddrが信頼するプロキシならXFFの右から読む（ADR-046 decision 2.2）
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = trustedProxyRemote
	req.Header.Set("X-Forwarded-For", "5.6.7.8, 10.0.0.2")

	mw := middleware.ClientIP(parseTrustedProxiesOrFail(t))
	var captured netip.Addr
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured, _ = middleware.ClientIPFrom(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)

	// 右から見て、10.0.0.2は信頼するプロキシなのでスキップ、5.6.7.8が客のIP
	if captured.String() != "5.6.7.8" {
		t.Errorf("ClientIP = %v, want 5.6.7.8", captured)
	}
}

func TestClientIP_TrustedProxy_AllXFFEntriesTrusted_UsesLeftmost(t *testing.T) {
	// すべてが信頼するプロキシなら最も左のアドレスを使う（ADR-046 decision 2.4）
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = trustedProxyRemote
	req.Header.Set("X-Forwarded-For", "10.0.0.5, 10.0.0.2")

	mw := middleware.ClientIP(parseTrustedProxiesOrFail(t))
	var captured netip.Addr
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured, _ = middleware.ClientIPFrom(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)

	if captured.String() != "10.0.0.5" {
		t.Errorf("ClientIP = %v, want 10.0.0.5 (leftmost)", captured)
	}
}

func TestClientIP_TrustedProxy_NoXFF_UsesRemoteAddr(t *testing.T) {
	// XFFヘッダがなければRemoteAddrを使う（ADR-046 decision 2.4末尾）
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = trustedProxyRemote

	mw := middleware.ClientIP(parseTrustedProxiesOrFail(t))
	var captured netip.Addr
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured, _ = middleware.ClientIPFrom(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)

	if captured.String() != "10.0.0.1" {
		t.Errorf("ClientIP = %v, want 10.0.0.1", captured)
	}
}

func TestClientIP_TrustedProxy_InvalidXFFEntry_FallsBackToRemoteAddr(t *testing.T) {
	// 右から見てIPとして解釈できない値があればRemoteAddrにフォールバック（ADR-046 decision 2.3）
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = trustedProxyRemote
	req.Header.Set("X-Forwarded-For", "5.6.7.8, not-an-ip")

	mw := middleware.ClientIP(parseTrustedProxiesOrFail(t))
	var captured netip.Addr
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured, _ = middleware.ClientIPFrom(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)

	if captured.String() != "10.0.0.1" {
		t.Errorf("ClientIP = %v, want 10.0.0.1 (fallback to RemoteAddr)", captured)
	}
}

func TestClientIP_IPv4MappedIPv6RemoteAddr(t *testing.T) {
	// IPv4射影IPv6はUnmapしてIPv4として扱う（ADR-046 decision 3）
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = "[::ffff:1.2.3.4]:5678"

	mw := middleware.ClientIP(nil)
	var captured netip.Addr
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured, _ = middleware.ClientIPFrom(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)

	if captured.String() != clientIPv4 {
		t.Errorf("ClientIP = %v, want %s (unmapped from IPv4-mapped IPv6)", captured, clientIPv4)
	}
}

func TestClientIP_InvalidRemoteAddr_NotSetInContext(t *testing.T) {
	// RemoteAddrが解釈できない場合はコンテキストに入れない（ADR-046）
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = "invalid"

	mw := middleware.ClientIP(nil)
	var ok bool
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, ok = middleware.ClientIPFrom(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)

	if ok {
		t.Error("ClientIPFrom should return ok=false when RemoteAddr is invalid")
	}
}

func TestClientIPFrom_NotInContext(t *testing.T) {
	_, ok := middleware.ClientIPFrom(context.Background())
	if ok {
		t.Error("ClientIPFrom should return ok=false for empty context")
	}
}

func TestParseTrustedProxies_IPv4MappedIPv6IsUnmapped(t *testing.T) {
	// リクエスト側（RemoteAddr・X-Forwarded-For）はIPv4射影IPv6をIPv4に直して判定するため、
	// 設定側も同じ形に直さないとプロキシとして認識されない（ADR-046 decision 3）
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "plain address", in: "::ffff:10.0.0.1", want: "10.0.0.1/32"},
		{name: "CIDR", in: "::ffff:10.0.0.0/104", want: "10.0.0.0/8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prefixes, err := middleware.ParseTrustedProxies(tt.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(prefixes) != 1 || prefixes[0].String() != tt.want {
				t.Errorf("prefixes = %v, want [%s]", prefixes, tt.want)
			}
		})
	}
}

func TestClientIP_TrustedProxyConfiguredAsIPv4MappedIPv6(t *testing.T) {
	trusted, err := middleware.ParseTrustedProxies("::ffff:10.0.0.1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var got netip.Addr
	h := middleware.ClientIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = middleware.ClientIPFrom(r.Context())
	}))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.5")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if want := netip.MustParseAddr("203.0.113.5"); got != want {
		t.Errorf("client IP = %v, want %v", got, want)
	}
}

func TestParseTrustedProxies_RejectsIPv4MappedPrefixShorterThan96(t *testing.T) {
	// /96より短いと射影の範囲外も含み、IPv4に直せない。そのままではUnmap済みの
	// リクエストのアドレスに一致せず設定が黙って効かなくなるため、起動時に拒否する
	if _, err := middleware.ParseTrustedProxies("::ffff:10.0.0.0/95"); err == nil {
		t.Error("ParseTrustedProxies error = nil, want an error")
	}
}
