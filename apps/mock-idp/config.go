package main

import (
	"net"
	"strings"

	"github.com/Haya372/ai-trial/mock-idp/internal/idp"
)

const (
	defaultPort = "9400"
	// Only the local machine may reach an IdP that mints tokens for any
	// typed email; containers override it to accept published traffic.
	defaultListenHost   = "127.0.0.1"
	defaultClientID     = "ai-trial"
	defaultClientSecret = "mock-idp-secret"
	// The Vite dev server and the preview server used by the E2E tests.
	defaultRedirectURIs = "http://localhost:5173/sso/callback,http://localhost:4173/sso/callback"
)

type config struct {
	addr string
	idp  idp.Config
}

func loadConfig(getenv func(string) string) config {
	get := func(key, fallback string) string {
		if v := getenv(key); v != "" {
			return v
		}

		return fallback
	}

	port := get("PORT", defaultPort)

	var redirectURIs []string
	for uri := range strings.SplitSeq(get("REDIRECT_URIS", defaultRedirectURIs), ",") {
		if uri = strings.TrimSpace(uri); uri != "" {
			redirectURIs = append(redirectURIs, uri)
		}
	}

	return config{
		addr: net.JoinHostPort(get("LISTEN_HOST", defaultListenHost), port),
		idp: idp.Config{
			// The browser and the backend must both reach the issuer at the
			// same URL (SPEC-012), so localhost is the default for both.
			Issuer:       strings.TrimSuffix(get("ISSUER", "http://localhost:"+port), "/"),
			ClientID:     get("CLIENT_ID", defaultClientID),
			ClientSecret: get("CLIENT_SECRET", defaultClientSecret),
			RedirectURIs: redirectURIs,
		},
	}
}
