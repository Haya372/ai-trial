//go:build integration

package ratelimit_test

import (
	"context"
	"testing"
	"time"

	infraratelimit "github.com/Haya372/ai-trial/backend/infrastructure/ratelimit"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

const testPolicyName = "test"

func TestRedisLimiter_CheckAllowedBeforeLimit(t *testing.T) {
	setupTest(t)
	limiter := infraratelimit.NewRedisLimiter(testRedisClient)
	policy := ratelimit.Policy{Name: testPolicyName, Limit: 3, Window: time.Minute}
	now := time.Now()

	// Record 2 times (below limit of 3)
	for range 2 {
		if err := limiter.Record(context.Background(), policy, "key1", now); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	d, err := limiter.Check(context.Background(), policy, "key1", now)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !d.Allowed {
		t.Error("Allowed should be true (count < limit)")
	}
	if d.RetryAfter != 0 {
		t.Errorf("RetryAfter should be 0 when allowed, got %v", d.RetryAfter)
	}
}

func TestRedisLimiter_CheckDeniedAtLimit(t *testing.T) {
	setupTest(t)
	limiter := infraratelimit.NewRedisLimiter(testRedisClient)
	policy := ratelimit.Policy{Name: testPolicyName, Limit: 3, Window: time.Minute}
	now := time.Now()

	// Record exactly limit times
	for i := range 3 {
		if err := limiter.Record(
			context.Background(), policy, "key2", now.Add(time.Duration(i)*time.Millisecond),
		); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	d, err := limiter.Check(context.Background(), policy, "key2", now.Add(10*time.Millisecond))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if d.Allowed {
		t.Error("Allowed should be false (count == limit)")
	}
	if d.RetryAfter <= 0 {
		t.Errorf("RetryAfter should be positive when denied, got %v", d.RetryAfter)
	}
}

func TestRedisLimiter_CheckRemovesOldRecords(t *testing.T) {
	setupTest(t)
	limiter := infraratelimit.NewRedisLimiter(testRedisClient)
	policy := ratelimit.Policy{Name: testPolicyName, Limit: 3, Window: time.Minute}
	past := time.Now().Add(-2 * time.Minute) // outside the window

	// Record in the past (outside the window)
	for range 5 {
		if err := limiter.Record(context.Background(), policy, "key3", past); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	now := time.Now()
	d, err := limiter.Check(context.Background(), policy, "key3", now)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !d.Allowed {
		t.Error("Allowed should be true: old records outside the window are pruned")
	}
}

func TestRedisLimiter_CheckDoesNotRecord(t *testing.T) {
	setupTest(t)
	limiter := infraratelimit.NewRedisLimiter(testRedisClient)
	policy := ratelimit.Policy{Name: testPolicyName, Limit: 1, Window: time.Minute}
	now := time.Now()

	// First check: no records yet
	d, err := limiter.Check(context.Background(), policy, "key4", now)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !d.Allowed {
		t.Error("Allowed should be true (nothing recorded yet)")
	}

	// Second check: still no records (Check must not record)
	d, err = limiter.Check(context.Background(), policy, "key4", now)
	if err != nil {
		t.Fatalf("second Check: %v", err)
	}
	if !d.Allowed {
		t.Error("Check should not have recorded; second Check should still be allowed")
	}
}

func TestRedisLimiter_RetryAfterCalculation(t *testing.T) {
	setupTest(t)
	limiter := infraratelimit.NewRedisLimiter(testRedisClient)
	window := 10 * time.Second
	policy := ratelimit.Policy{Name: testPolicyName, Limit: 1, Window: window}
	start := time.Now()

	if err := limiter.Record(context.Background(), policy, "key5", start); err != nil {
		t.Fatalf("Record: %v", err)
	}

	// Check 2 seconds after the first record
	now := start.Add(2 * time.Second)
	d, err := limiter.Check(context.Background(), policy, "key5", now)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if d.Allowed {
		t.Fatal("should be denied")
	}

	// RetryAfter = oldest + window - now = start + 10s - (start+2s) ≈ 8s
	want := 8 * time.Second
	tolerance := 100 * time.Millisecond
	if d.RetryAfter < want-tolerance || d.RetryAfter > want+tolerance {
		t.Errorf("RetryAfter = %v, want ~%v", d.RetryAfter, want)
	}
}
