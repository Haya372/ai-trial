//go:build integration

package redis_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	goredis "github.com/redis/go-redis/v9"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
)

var testRedisClient *goredis.Client

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

// runTests holds the setup so that its deferred cleanup runs before
// TestMain exits: os.Exit skips deferred calls.
func runTests(m *testing.M) int {
	ctx := context.Background()

	c, err := tcredis.Run(ctx, "redis:8.2-alpine")
	if err != nil {
		panic("start redis container: " + err.Error())
	}
	defer func() {
		if err := c.Terminate(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "terminate redis container: %v\n", err)
		}
	}()

	connStr, err := c.ConnectionString(ctx)
	if err != nil {
		panic("get redis connection string: " + err.Error())
	}

	opts, err := goredis.ParseURL(connStr)
	if err != nil {
		panic("parse redis URL: " + err.Error())
	}
	testRedisClient = goredis.NewClient(opts)
	defer func() {
		if err := testRedisClient.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "close redis client: %v\n", err)
		}
	}()

	return m.Run()
}

func setupTest(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		if err := testRedisClient.FlushAll(context.Background()).Err(); err != nil {
			t.Errorf("flush redis: %v", err)
		}
	})
}
