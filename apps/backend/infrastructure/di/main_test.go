//nolint:testpackage // shares package with the other container tests
package di

import (
	"os"
	"testing"
)

// NewContainer resolves the Redis client eagerly to validate REDIS_URL, so
// every test that builds the container needs one. The client never connects
// at construction, so no Redis server is required. Tests that exercise a
// missing or invalid value override it with t.Setenv.
func TestMain(m *testing.M) {
	if os.Getenv("REDIS_URL") == "" {
		if err := os.Setenv("REDIS_URL", "redis://localhost:6379/0"); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}
