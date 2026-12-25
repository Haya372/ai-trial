package main

import (
	"net/http"
	"testing"
	"time"
)

func TestNewHTTPServer_setsTimeouts(t *testing.T) {
	srv := newHTTPServer(":8080", http.NotFoundHandler())

	if srv.Addr != ":8080" {
		t.Errorf("Addr = %q, want :8080", srv.Addr)
	}
	if srv.ReadHeaderTimeout != 10*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 10s", srv.ReadHeaderTimeout)
	}
	// A client that trickles the body must not hold a connection forever (ADR-054).
	if srv.ReadTimeout != 30*time.Second {
		t.Errorf("ReadTimeout = %v, want 30s", srv.ReadTimeout)
	}
}
