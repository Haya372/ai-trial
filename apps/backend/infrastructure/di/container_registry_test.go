//nolint:testpackage // shares package with the other container test
package di

import (
	"context"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
)

// The registry has no external dependencies, so this test does not need a
// database or OTEL endpoint.
func TestNewContainer_templateRegistryIsValid(t *testing.T) {
	c, err := NewContainer(context.Background())
	if err != nil {
		t.Fatalf("NewContainer error = %v", err)
	}

	err = c.Invoke(func(r emailnotification.TemplateRegistry) {
		for _, kind := range []emailnotification.EmailKind{
			emailnotification.EmailKindAccountLocked,
			emailnotification.EmailKindPasswordReset,
		} {
			if _, err := r.Template(kind); err != nil {
				t.Errorf("Template(%q) error = %v", kind, err)
			}
		}
	})
	if err != nil {
		t.Fatalf("Invoke(TemplateRegistry) error = %v", err)
	}
}
