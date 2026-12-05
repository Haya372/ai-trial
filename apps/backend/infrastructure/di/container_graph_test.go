//nolint:testpackage // tests the unexported providers list
package di

import (
	"testing"

	"github.com/go-chi/chi/v5"
	"go.uber.org/dig"
)

// TestProviders_ResolveRouter checks that every dependency of the router is
// provided. Handler tests build handlers directly, so a missing provider
// would otherwise surface only when the backend starts.
func TestProviders_ResolveRouter(t *testing.T) {
	c := dig.New(dig.DryRun(true))
	for _, p := range providers(t.Context()) {
		if err := c.Provide(p); err != nil {
			t.Fatalf("provide: %v", err)
		}
	}
	if err := c.Invoke(func(*chi.Mux) {}); err != nil {
		t.Fatalf("resolve router: %v", err)
	}
}
