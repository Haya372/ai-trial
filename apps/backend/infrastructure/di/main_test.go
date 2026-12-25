package di

import (
	"os"
	"testing"
)

// testTwoFactorMasterKeys is a fixed key for tests only (32 zero bytes).
const testTwoFactorMasterKeys = "1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// NewContainer resolves the Redis client eagerly to validate REDIS_URL, and
// the two-factor master keys to validate TWO_FACTOR_MASTER_KEYS, so every
// test that builds the container needs both. The client never connects at
// construction, so no Redis server is required. Tests that exercise a
// missing or invalid value override them with t.Setenv.
func TestMain(m *testing.M) {
	defaults := map[string]string{
		"REDIS_URL":              "redis://localhost:6379/0",
		"TWO_FACTOR_MASTER_KEYS": testTwoFactorMasterKeys,
	}
	for key, value := range defaults {
		if os.Getenv(key) == "" {
			if err := os.Setenv(key, value); err != nil {
				panic(err)
			}
		}
	}
	os.Exit(m.Run())
}
