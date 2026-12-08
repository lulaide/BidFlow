package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"time"

	"bidflow/internal/metrics"
	"bidflow/internal/model"
	"github.com/redis/go-redis/v9"
)

const (
	auctionDetailKeyPrefix   = "bidflow:auction:detail:"
	auctionPubNullKeyPrefix  = "bidflow:auction:pub_null:"
	hotRankZSetKey           = "bidflow:rank:hot_auctions"
	nullCacheSentinel        = "__NULL__"
	detailCacheBaseTTL       = 30 * time.Second
	detailCacheJitterMax     = 10 * time.Second
	nullCacheTTL             = 5 * time.Second
	hotRankTTL               = 10 * time.Minute
)

// AuctionCache 实现热点拍品详情的 Redis Cache-Aside 读缓存，以及基于 ZSET 的实时竞拍热榜。
type AuctionCache struct {
	client *redis.Client
}

func NewAuctionCache(client *redis.Client) *AuctionCache {
	return &AuctionCache{client: client}
}

func (c *AuctionCache) GetDetail(ctx context.Context, auctionID uint64) (*model.AuctionDetailSnapshot, bool, error) {
	if c == nil || c.client == nil {
		return nil, false, nil
	}
	raw, err := c.client.Get(ctx, auctionDetailKey(auctionID)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			metrics.CacheRequestsTotal.WithLabelValues("auction_detail", "miss").Inc()
			return nil, false, nil
		}
		metrics.CacheRequestsTotal.WithLabelValues("auction_detail", "error").Inc()
		return nil, false, err
	}
	if raw == nullCacheSentinel {
		metrics.CacheRequestsTotal.WithLabelValues("auction_detail", "null_hit").Inc()
		return nil, true, model.ErrNotFound
	}

	var snap model.AuctionDetailSnapshot
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		metrics.CacheRequestsTotal.WithLabelValues("auction_detail", "error").Inc()
		return nil, false, err
	}
	metrics.CacheRequestsTotal.WithLabelValues("auction_detail", "hit").Inc()
	// 缓存命中时用当前 UTC 时钟刷新派生展示状态与 server_now，确保倒计时与状态不因缓存延迟而失真。
	now := time.Now().UTC()
	startsAt, err1 := time.Parse(time.RFC3339Nano, snap.Auction.StartsAt)
	endAt, err2 := time.Parse(time.RFC3339Nano, snap.Auction.EndAt)
	if err1 == nil && err2 == nil {
		snap.Auction.DisplayStatus = model.DeriveDisplayStatus(snap.Auction.Status, startsAt, endAt, now)
	}
	snap.ServerNow = now.Format(time.RFC3339Nano)
	snap.CacheHit = true
	return &snap, true, nil
}

func (c *AuctionCache) SetDetail(ctx context.Context, auctionID uint64, snap *model.AuctionDetailSnapshot) error {
	if c == nil || c.client == nil || snap == nil {
		return nil
	}
	toStore := *snap
	toStore.CacheHit = false
	raw, err := json.Marshal(&toStore)
	if err != nil {
		return err
	}
	ttl := detailCacheBaseTTL + time.Duration(rand.Int64N(int64(detailCacheJitterMax)))
	return c.client.Set(ctx, auctionDetailKey(auctionID), raw, ttl).Err()
}

func (c *AuctionCache) SetDetailNotFound(ctx context.Context, auctionID uint64) error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Set(ctx, auctionDetailKey(auctionID), nullCacheSentinel, nullCacheTTL).Err()
}

// IsPublicIDNotFound 检查不存在的 public_id 是否命中短 TTL 空值缓存，防止随机 ULID 缓存穿透。
func (c *AuctionCache) IsPublicIDNotFound(ctx context.Context, publicID string) bool {
	if c == nil || c.client == nil {
		return false
	}
	n, err := c.client.Exists(ctx, auctionPubNullKeyPrefix+publicID).Result()
	if err == nil && n > 0 {
		metrics.CacheRequestsTotal.WithLabelValues("auction_detail", "null_hit").Inc()
		return true
	}
	return false
}

func (c *AuctionCache) SetPublicIDNotFound(ctx context.Context, publicID string) error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Set(ctx, auctionPubNullKeyPrefix+publicID, nullCacheSentinel, nullCacheTTL).Err()
}

func (c *AuctionCache) InvalidateDetail(ctx context.Context, auctionID uint64) error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Del(ctx, auctionDetailKey(auctionID)).Err()
}

// UpdateHotScore 使用 Redis 6.2+ ZADD GT 单调更新热榜出价数。
// GT 保证只在新分数严格大于旧分数时才更新，防止并发乱序回写旧值导致榜单倒退。
func (c *AuctionCache) UpdateHotScore(ctx context.Context, auctionID, bidCount uint64) error {
	if c == nil || c.client == nil {
		return nil
	}
	pipe := c.client.Pipeline()
	pipe.ZAddArgs(ctx, hotRankZSetKey, redis.ZAddArgs{
		GT: true,
		Members: []redis.Z{{
			Score:  float64(bidCount),
			Member: strconv.FormatUint(auctionID, 10),
		}},
	})
	pipe.Expire(ctx, hotRankZSetKey, hotRankTTL)
	_, err := pipe.Exec(ctx)
	return err
}

func (c *AuctionCache) RemoveFromHotRank(ctx context.Context, auctionID uint64) error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.ZRem(ctx, hotRankZSetKey, strconv.FormatUint(auctionID, 10)).Err()
}

func (c *AuctionCache) TopHotAuctionIDs(ctx context.Context, limit int) ([]uint64, bool, error) {
	if c == nil || c.client == nil {
		return nil, false, nil
	}
	members, err := c.client.ZRevRange(ctx, hotRankZSetKey, 0, int64(limit-1)).Result()
	if err != nil {
		metrics.CacheRequestsTotal.WithLabelValues("hot_rank", "error").Inc()
		return nil, false, err
	}
	if len(members) == 0 {
		metrics.CacheRequestsTotal.WithLabelValues("hot_rank", "miss").Inc()
		return nil, false, nil
	}
	ids := make([]uint64, 0, len(members))
	for _, m := range members {
		id, err := strconv.ParseUint(m, 10, 64)
		if err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	metrics.CacheRequestsTotal.WithLabelValues("hot_rank", "hit").Inc()
	return ids, true, nil
}

func (c *AuctionCache) SeedHotRank(ctx context.Context, entries []redis.Z) error {
	if c == nil || c.client == nil || len(entries) == 0 {
		return nil
	}
	pipe := c.client.Pipeline()
	pipe.ZAddArgs(ctx, hotRankZSetKey, redis.ZAddArgs{
		GT:      true,
		Members: entries,
	})
	pipe.Expire(ctx, hotRankZSetKey, hotRankTTL)
	_, err := pipe.Exec(ctx)
	return err
}

func auctionDetailKey(auctionID uint64) string {
	return fmt.Sprintf("%s%d", auctionDetailKeyPrefix, auctionID)
}
