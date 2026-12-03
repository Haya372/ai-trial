//nolint:testpackage // shares package with the other container tests
package di

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Haya372/ai-trial/backend/usecase/sso"
)

func setMockIdPEnv(t *testing.T) {
	t.Helper()
	t.Setenv("WEB_APP_ORIGIN", "http://localhost:5173")
	t.Setenv("SSO_MOCK_ENABLED", "true")
	t.Setenv("SSO_MOCK_ISSUER", "http://localhost:9400")
	t.Setenv("SSO_MOCK_CLIENT_ID", "ai-trial")
	t.Setenv("SSO_MOCK_CLIENT_SECRET", "mock-idp-secret")
	t.Setenv("SSO_MOCK_REDIRECT_URI", "http://localhost:5173/sso/callback")
}

func invokeRegistry(t *testing.T) *sso.IdentityProviderRegistry {
	t.Helper()
	c, err := NewContainer(context.Background())
	if err != nil {
		t.Fatalf("NewContainer error = %v", err)
	}
	var registry *sso.IdentityProviderRegistry
	if err := c.Invoke(func(r *sso.IdentityProviderRegistry) { registry = r }); err != nil {
		t.Fatalf("Invoke(IdentityProviderRegistry) error = %v", err)
	}
	return registry
}

func TestNewContainer_registersMockIdPWhenEnabled(t *testing.T) {
	// The issuer is not running: registering must not contact the IdP, so
	// the backend starts while the IdP is down (ADR-043).
	setMockIdPEnv(t)

	if _, err := invokeRegistry(t).Get("mock"); err != nil {
		t.Errorf("Get(mock) error = %v, want the mock IdP registered", err)
	}
}

func TestNewContainer_doesNotRegisterMockIdPUnlessEnabled(t *testing.T) {
	for _, enabled := range []string{"", "false"} {
		t.Run(enabled, func(t *testing.T) {
			setMockIdPEnv(t)
			t.Setenv("SSO_MOCK_ENABLED", enabled)

			if _, err := invokeRegistry(t).Get("mock"); !errors.Is(err, sso.ErrUnknownIdentityProvider) {
				t.Errorf("Get(mock) error = %v, want ErrUnknownIdentityProvider", err)
			}
		})
	}
}

func TestNewContainer_rejectsIncompleteMockIdPConfig(t *testing.T) {
	for _, key := range []string{
		"SSO_MOCK_ENABLED",
		"SSO_MOCK_ISSUER",
		"SSO_MOCK_CLIENT_ID",
		"SSO_MOCK_CLIENT_SECRET",
		"SSO_MOCK_REDIRECT_URI",
	} {
		t.Run(key, func(t *testing.T) {
			setMockIdPEnv(t)
			if key == "SSO_MOCK_ENABLED" {
				t.Setenv(key, "yes please")
			} else {
				t.Setenv(key, "")
			}

			if _, err := NewContainer(context.Background()); err == nil {
				t.Errorf("NewContainer error = nil with a bad %s, want a startup error", key)
			}
		})
	}
}

func TestNewContainer_reportsEveryMissingMockIdPVariable(t *testing.T) {
	setMockIdPEnv(t)
	t.Setenv("SSO_MOCK_ISSUER", "")
	t.Setenv("SSO_MOCK_CLIENT_SECRET", "")

	_, err := NewContainer(context.Background())
	if err == nil {
		t.Fatal("NewContainer error = nil, want a startup error")
	}
	for _, name := range []string{"SSO_MOCK_ISSUER", "SSO_MOCK_CLIENT_SECRET"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
}
