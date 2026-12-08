package store

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"bidflow/internal/metrics"
	"github.com/redis/go-redis/v9"
	"golang.org/x/time/rate"
)

// slidingWindowLua 在 Redis 单线程内原子执行基于 ZSET 的滑动窗口限流（消除固定窗口临界突刺）。
var slidingWindowLua = redis.NewScript(`
local key = KEYS[1]
local now_ms = tonumber(ARGV[1])
local window_ms = tonumber(ARGV[2])
local limit = tonumber(ARGV[3])
local member = ARGV[4]

redis.call('ZREMRANGEBYSCORE', key, '-inf', now_ms - window_ms)
local count = redis.call('ZCARD', key)
if count >= limit then
    return 0
end
redis.call('ZADD', key, now_ms, member)
redis.call('PEXPIRE', key, window_ms)
return 1
`)

type RateLimiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) bool
}

// HybridRateLimiter 优先执行 Redis Lua 滑动窗口限流；
// 当 Redis 异常时自动降级为有界的进程内令牌桶（golang.org/x/time/rate）兜底保护数据库。
type HybridRateLimiter struct {
	client *redis.Client

	mu       sync.Mutex
	fallback map[string]*localLimiterEntry
	maxKeys  int
	seq      uint64
}

type localLimiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

func NewHybridRateLimiter(client *redis.Client) *HybridRateLimiter {
	return &HybridRateLimiter{
		client:   client,
		fallback: make(map[string]*localLimiterEntry),
		maxKeys:  10000,
	}
}

func (l *HybridRateLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) bool {
	if limit <= 0 {
		return true
	}

	if l.client != nil {
		now := time.Now().UTC()
		nowMs := now.UnixMilli()
		l.mu.Lock()
		l.seq++
		member := fmt.Sprintf("%d-%d", now.UnixNano(), l.seq)
		l.mu.Unlock()

		res, err := slidingWindowLua.Run(ctx, l.client, []string{"bidflow:rl:" + key}, nowMs, window.Milliseconds(), limit, member).Int()
		if err == nil {
			if res == 1 {
				metrics.RateLimitTotal.WithLabelValues("redis", "allowed").Inc()
				return true
			}
			metrics.RateLimitTotal.WithLabelValues("redis", "blocked").Inc()
			return false
		}
		slog.Warn("redis rate limiter degraded to local token bucket", "key", key, "error", err)
	}

	allowed := l.allowLocal(key, limit, window)
	if allowed {
		metrics.RateLimitTotal.WithLabelValues("local_fallback", "allowed").Inc()
	} else {
		metrics.RateLimitTotal.WithLabelValues("local_fallback", "blocked").Inc()
	}
	return allowed
}

func (l *HybridRateLimiter) allowLocal(key string, limit int, window time.Duration) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.fallback) >= l.maxKeys {
		cutoff := now.Add(-5 * time.Minute)
		for k, entry := range l.fallback {
			if entry.lastSeen.Before(cutoff) {
				delete(l.fallback, k)
			}
		}
		if len(l.fallback) >= l.maxKeys {
			clear(l.fallback)
		}
	}

	entry, ok := l.fallback[key]
	if !ok {
		interval := window / time.Duration(limit)
		if interval <= 0 {
			interval = time.Millisecond
		}
		entry = &localLimiterEntry{
			limiter: rate.NewLimiter(rate.Every(interval), limit),
		}
		l.fallback[key] = entry
	}
	entry.lastSeen = now
	return entry.limiter.AllowN(now, 1)
}
