package di

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"

	"github.com/Haya372/ai-trial/backend/infrastructure/idp"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
)

// mockProvider is the provider value of the local-only mock IdP
// (apps/mock-idp). It must never be enabled in production (SPEC-012).
const mockProvider = "mock"

var errIncompleteIdPConfig = errors.New("incomplete identity provider config")

func newIdentityProviderRegistry() (*sso.IdentityProviderRegistry, error) {
	providers := map[string]sso.IdentityProvider{}
	enabled, err := parseOptionalBool(os.Getenv("SSO_MOCK_ENABLED"))
	if err != nil {
		return nil, fmt.Errorf("SSO_MOCK_ENABLED: %w", err)
	}
	if enabled {
		cfg, err := oidcConfigFromEnv("SSO_MOCK_")
		if err != nil {
			return nil, err
		}
		providers[mockProvider] = idp.NewOIDCProvider(cfg, &http.Client{Timeout: idp.HTTPTimeout})
	}
	return sso.NewIdentityProviderRegistry(providers), nil
}

func parseOptionalBool(raw string) (bool, error) {
	if raw == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("parse bool: %w", err)
	}
	return b, nil
}

func oidcConfigFromEnv(prefix string) (idp.Config, error) {
	cfg := idp.Config{
		Issuer:       os.Getenv(prefix + "ISSUER"),
		ClientID:     os.Getenv(prefix + "CLIENT_ID"),
		ClientSecret: os.Getenv(prefix + "CLIENT_SECRET"),
		RedirectURI:  os.Getenv(prefix + "REDIRECT_URI"),
	}
	var errs []error
	for _, v := range []struct{ name, value string }{
		{"ISSUER", cfg.Issuer},
		{"CLIENT_ID", cfg.ClientID},
		{"CLIENT_SECRET", cfg.ClientSecret},
		{"REDIRECT_URI", cfg.RedirectURI},
	} {
		if v.value == "" {
			errs = append(errs, fmt.Errorf("%w: %s%s is not set", errIncompleteIdPConfig, prefix, v.name))
		}
	}
	if len(errs) > 0 {
		return idp.Config{}, errors.Join(errs...)
	}
	return cfg, nil
}
