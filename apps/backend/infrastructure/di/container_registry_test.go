//nolint:testpackage // shares package with the other container test
package di

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

// The registry has no external dependencies, so this test does not need a
// database or OTEL endpoint.
func TestNewContainer_templateRegistryIsValid(t *testing.T) {
	t.Setenv("WEB_APP_ORIGIN", "http://localhost:5173")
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

func TestNewContainer_rejectsMissingOrInvalidWebAppOrigin(t *testing.T) {
	for _, raw := range []string{"", "https://app.example.com/"} {
		t.Run(raw, func(t *testing.T) {
			t.Setenv("WEB_APP_ORIGIN", raw)
			if _, err := NewContainer(context.Background()); !errors.Is(err, authuc.ErrInvalidWebAppOrigin) {
				t.Errorf("NewContainer error = %v, want ErrInvalidWebAppOrigin", err)
			}
		})
	}
}

func TestNewContainer_providesWebAppOrigin(t *testing.T) {
	t.Setenv("WEB_APP_ORIGIN", "https://app.example.com")
	c, err := NewContainer(context.Background())
	if err != nil {
		t.Fatalf("NewContainer error = %v", err)
	}
	err = c.Invoke(func(o authuc.WebAppOrigin) {
		if got, want := o.ResetRequestURL(), "https://app.example.com/password-reset/request"; got != want {
			t.Errorf("ResetRequestURL() = %q, want %q", got, want)
		}
	})
	if err != nil {
		t.Fatalf("Invoke(WebAppOrigin) error = %v", err)
	}
}

func TestNewContainer_rejectsMissingOrInvalidRedisURL(t *testing.T) {
	t.Setenv("WEB_APP_ORIGIN", "http://localhost:5173")
	for _, raw := range []string{"", "http://localhost:6379"} {
		t.Run(raw, func(t *testing.T) {
			t.Setenv("REDIS_URL", raw)
			if _, err := NewContainer(context.Background()); err == nil {
				t.Errorf("NewContainer error = nil with REDIS_URL %q, want a startup error", raw)
			}
		})
	}
}

// The server closes the Redis client only after in-flight requests finish
// (cmd/server run), so canceling the context NewContainer was built with,
// which happens on the shutdown signal, must not close it.
func TestNewContainer_redisClientOutlivesContainerContext(t *testing.T) {
	t.Setenv("WEB_APP_ORIGIN", "http://localhost:5173")
	// Nothing listens here, so an open client fails with a dial error
	// rather than redis.ErrClosed.
	t.Setenv("REDIS_URL", "redis://127.0.0.1:1/0")
	ctx, cancel := context.WithCancel(context.Background())
	c, err := NewContainer(ctx)
	if err != nil {
		t.Fatalf("NewContainer error = %v", err)
	}
	cancel()

	err = c.Invoke(func(client *redis.Client) {
		t.Cleanup(func() {
			if err := client.Close(); err != nil {
				t.Errorf("Close error = %v", err)
			}
		})
		// Give a context-bound closer time to run, so the test fails if one exists.
		time.Sleep(50 * time.Millisecond)
		if err := client.Ping(context.Background()).Err(); errors.Is(err, redis.ErrClosed) {
			t.Errorf("Ping error = %v, want the client to stay open", err)
		}
	})
	if err != nil {
		t.Fatalf("Invoke(*redis.Client) error = %v", err)
	}
}
