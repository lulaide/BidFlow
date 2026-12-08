package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"bidflow/internal/metrics"
	"bidflow/internal/model"
	"bidflow/internal/store"
)

// EventPublisher 解耦出价事务与实时广播（第 5 步接入 Redis Pub/Sub Fast-Path）。
type EventPublisher interface {
	PublishAuctionEvent(ctx context.Context, ev *model.AuctionEvent) error
}

type BidRateConfig struct {
	UserLimit       int
	PerAuctionLimit int
	Window          time.Duration
}

type BidService struct {
	bids      *store.BidStore
	cache     *store.AuctionCache
	limiter   store.RateLimiter
	publisher EventPublisher
	rateCfg   BidRateConfig
}

func NewBidService(
	bids *store.BidStore,
	cache *store.AuctionCache,
	limiter store.RateLimiter,
	publisher EventPublisher,
	rateCfg BidRateConfig,
) *BidService {
	if rateCfg.Window <= 0 {
		rateCfg.Window = 5 * time.Second
	}
	return &BidService{
		bids:      bids,
		cache:     cache,
		limiter:   limiter,
		publisher: publisher,
		rateCfg:   rateCfg,
	}
}

type PlaceBidInput struct {
	AuctionID uint64
	BidderID  uint64
	Amount    int64
	RequestID string
}

func (s *BidService) PlaceBid(ctx context.Context, in PlaceBidInput) (*model.PlaceBidResult, error) {
	reqID := strings.TrimSpace(in.RequestID)
	if in.AuctionID == 0 || in.Amount <= 0 || len(reqID) == 0 || len(reqID) > 64 {
		return nil, fmt.Errorf("%w: auction_id, positive amount, and request_id (1-64 chars) are required", model.ErrInvalidInput)
	}

	// 限流严格放在数据库事务之外，避免被限流的请求占用数据库连接。
	if s.limiter != nil {
		userKey := fmt.Sprintf("bid:u:%d", in.BidderID)
		auctionUserKey := fmt.Sprintf("bid:a:%d:u:%d", in.AuctionID, in.BidderID)
		if !s.limiter.Allow(ctx, userKey, s.rateCfg.UserLimit, s.rateCfg.Window) ||
			!s.limiter.Allow(ctx, auctionUserKey, s.rateCfg.PerAuctionLimit, s.rateCfg.Window) {
			metrics.BidsTotal.WithLabelValues("rate_limited").Inc()
			return nil, model.ErrRateLimited
		}
	}

	txStart := time.Now()
	res, err := s.bids.PlaceBid(ctx, store.PlaceBidTxInput{
		AuctionID: in.AuctionID,
		BidderID:  in.BidderID,
		Amount:    in.Amount,
		RequestID: reqID,
	})
	metrics.BidTxDuration.Observe(time.Since(txStart).Seconds())

	if err != nil {
		metrics.BidsTotal.WithLabelValues(classifyBidError(err)).Inc()
		return nil, err
	}

	if res.Idempotent {
		metrics.BidsTotal.WithLabelValues("idempotent").Inc()
		return res, nil
	}

	metrics.BidsTotal.WithLabelValues("ok").Inc()

	// 事务提交后执行 Redis 副作用：Cache-Aside 删除旧详情缓存 + ZADD GT 单调更新热榜。
	if s.cache != nil {
		if invErr := s.cache.InvalidateDetail(ctx, in.AuctionID); invErr != nil {
			slog.Warn("failed to invalidate auction detail cache after bid", "auction_id", in.AuctionID, "error", invErr)
		}
		if rankErr := s.cache.UpdateHotScore(ctx, in.AuctionID, res.BidCount); rankErr != nil {
			slog.Warn("failed to update hot rank zset after bid", "auction_id", in.AuctionID, "error", rankErr)
		}
	}

	if s.publisher != nil && res.Event != nil {
		if pubErr := s.publisher.PublishAuctionEvent(ctx, res.Event); pubErr != nil {
			// Fast-Path 推送失败不影响已提交的出价，Worker 会通过 Outbox 扫描 published_at IS NULL 兜底补发。
			slog.Warn("fast-path event publish failed, worker outbox will replay",
				"auction_id", in.AuctionID,
				"seq", res.Event.Seq,
				"error", pubErr,
			)
		}
	}

	return res, nil
}

func classifyBidError(err error) string {
	switch {
	case errors.Is(err, model.ErrBidTooLow):
		return "too_low"
	case errors.Is(err, model.ErrInsufficientFund):
		return "insufficient_balance"
	case errors.Is(err, model.ErrIdempotencyConflict):
		return "idempotency_conflict"
	case errors.Is(err, model.ErrAuctionNotStarted), errors.Is(err, model.ErrAuctionEnded), errors.Is(err, model.ErrAuctionNotOpen):
		return "not_live"
	case errors.Is(err, model.ErrSelfBidForbidden):
		return "self_bid"
	default:
		return "error"
	}
}
