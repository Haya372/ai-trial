// Command mock-idp runs an OpenID Connect provider for local development and
// E2E tests. It accepts any email typed into its login form, so it must never
// be deployed to production.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/Haya372/ai-trial/mock-idp/internal/idp"
)

func main() {
	cfg := loadConfig(os.Getenv)

	// A fresh key per start keeps no secret on disk; the RFC 7638 kid changes
	// with it, so relying parties refetch the JWKS after a restart.
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		slog.Error("generate signing key", "error", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              cfg.addr,
		Handler:           idp.NewServer(cfg.idp, idp.NewSigner(key), time.Now),
		ReadHeaderTimeout: 5 * time.Second,
	}

	slog.Info("mock IdP listening", "addr", cfg.addr, "issuer", cfg.idp.Issuer)

	if err := srv.ListenAndServe(); err != nil {
		slog.Error("serve", "error", err)
		os.Exit(1)
	}
}
