package main

import (
	"slices"
	"testing"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadConfig_NoEnv_ReturnsLocalDefaults(t *testing.T) {
	cfg := loadConfig(envOf(nil))

	// Only the local machine: the IdP mints tokens for any typed email.
	if cfg.addr != "127.0.0.1:"+defaultPort || cfg.idp.Issuer != "http://localhost:"+defaultPort {
		t.Errorf("addr = %q, issuer = %q, want port %s on localhost", cfg.addr, cfg.idp.Issuer, defaultPort)
	}

	if cfg.idp.ClientID != defaultClientID || cfg.idp.ClientSecret != defaultClientSecret {
		t.Errorf("client = %q/%q, want defaults", cfg.idp.ClientID, cfg.idp.ClientSecret)
	}

	if !slices.Contains(cfg.idp.RedirectURIs, "http://localhost:5173/sso/callback") {
		t.Errorf("redirect URIs = %v, want the Vite dev server callback", cfg.idp.RedirectURIs)
	}
}

func TestLoadConfig_Env_OverridesDefaults(t *testing.T) {
	cfg := loadConfig(envOf(map[string]string{
		"PORT":          "9999",
		"LISTEN_HOST":   "0.0.0.0",
		"ISSUER":        "http://127.0.0.1:9999/",
		"CLIENT_ID":     "id",
		"CLIENT_SECRET": "secret",
		"REDIRECT_URIS": " http://a.test/cb , http://b.test/cb ",
	}))

	if cfg.addr != "0.0.0.0:9999" {
		t.Errorf("addr = %q, want 0.0.0.0:9999", cfg.addr)
	}

	// go-oidc compares the issuer exactly, and endpoints are built by appending paths.
	if cfg.idp.Issuer != "http://127.0.0.1:9999" {
		t.Errorf("issuer = %q, want the trailing slash trimmed", cfg.idp.Issuer)
	}

	if cfg.idp.ClientID != "id" || cfg.idp.ClientSecret != "secret" {
		t.Errorf("client = %q/%q, want id/secret", cfg.idp.ClientID, cfg.idp.ClientSecret)
	}

	if !slices.Equal(cfg.idp.RedirectURIs, []string{"http://a.test/cb", "http://b.test/cb"}) {
		t.Errorf("redirect URIs = %q, want both URIs trimmed", cfg.idp.RedirectURIs)
	}
}
