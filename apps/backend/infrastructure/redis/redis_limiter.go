// Package redis provides the Redis-backed implementation of the
// ratelimit.Limiter port (ADR-045).
package redis

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

// RedisLimiter implements ratelimit.Limiter using a Redis sorted-set per
// policy+key combination. Each member records one event; the score is the
// Unix millisecond timestamp so old entries can be pruned with a range query.
type RedisLimiter struct {
	client *goredis.Client
}

// NewRedisLimiter creates a RedisLimiter backed by the given redis.Client.
func NewRedisLimiter(client *goredis.Client) *RedisLimiter {
	return &RedisLimiter{client: client}
}

// redisKey returns the sorted-set key for the policy+key pair (ADR-045, decision 3).
func redisKey(policy ratelimit.Policy, key string) string {
	return fmt.Sprintf("ratelimit:%s:%s", policy.Name, key)
}

// Check removes records outside the sliding window, then reads the count and
// (if the limit is reached) the oldest remaining score to compute RetryAfter.
// All reads are wrapped in a single MULTI/EXEC pipeline (ADR-045, decision 5).
func (l *RedisLimiter) Check(
	ctx context.Context, policy ratelimit.Policy, key string, now time.Time,
) (ratelimit.Decision, error) {
	k := redisKey(policy, key)
	windowStart := now.Add(-policy.Window)
	windowStartMs := windowStart.UnixMilli()

	var countCmd *goredis.IntCmd
	var oldestCmd *goredis.ZSliceCmd

	_, err := l.client.TxPipelined(ctx, func(pipe goredis.Pipeliner) error {
		// Remove members whose score (timestamp) is older than the window start.
		pipe.ZRemRangeByScore(ctx, k, "-inf", strconv.FormatInt(windowStartMs, 10))
		// Count remaining members.
		countCmd = pipe.ZCard(ctx, k)
		// Fetch the oldest member with its score (lowest score = earliest time).
		oldestCmd = pipe.ZRangeWithScores(ctx, k, 0, 0)
		return nil
	})
	if err != nil {
		return ratelimit.Decision{}, fmt.Errorf("redis Check pipeline: %w", err)
	}

	count := countCmd.Val()
	if count < int64(policy.Limit) {
		return ratelimit.Decision{Allowed: true}, nil
	}

	// Compute RetryAfter from the oldest record (ADR-045, decision 6).
	var retryAfter time.Duration
	if oldest := oldestCmd.Val(); len(oldest) > 0 {
		oldestMs := int64(oldest[0].Score)
		oldestTime := time.UnixMilli(oldestMs)
		retryAfter = max(oldestTime.Add(policy.Window).Sub(now), 0)
	}

	return ratelimit.Decision{Allowed: false, RetryAfter: retryAfter}, nil
}

// Record adds one timestamped event to the sorted set and refreshes its TTL
// to the window length. Both operations are wrapped in a single MULTI/EXEC
// pipeline (ADR-045, decision 5).
func (l *RedisLimiter) Record(ctx context.Context, policy ratelimit.Policy, key string, now time.Time) error {
	k := redisKey(policy, key)
	nowMs := now.UnixMilli()
	// Combine timestamp + cryptographically random suffix to ensure uniqueness
	// even for concurrent requests at the same millisecond (ADR-045, decision 3).
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Errorf("generate random member suffix: %w", err)
	}
	member := fmt.Sprintf("%d-%s", nowMs, hex.EncodeToString(buf[:]))

	_, err := l.client.TxPipelined(ctx, func(pipe goredis.Pipeliner) error {
		pipe.ZAdd(ctx, k, goredis.Z{Score: float64(nowMs), Member: member})
		pipe.PExpire(ctx, k, policy.Window)
		return nil
	})
	if err != nil {
		return fmt.Errorf("redis Record pipeline: %w", err)
	}
	return nil
}
