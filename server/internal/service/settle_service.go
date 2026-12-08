package service

import (
	"context"
	"log/slog"

	"bidflow/internal/metrics"
	"bidflow/internal/model"
	"bidflow/internal/store"
)

type SettleService struct {
	settle    *store.SettleStore
	cache     *store.AuctionCache
	publisher EventPublisher
}

func NewSettleService(
	settle *store.SettleStore,
	cache *store.AuctionCache,
	publisher EventPublisher,
) *SettleService {
	return &SettleService{
		settle:    settle,
		cache:     cache,
		publisher: publisher,
	}
}

// SettleDueBatch 扫描到期场次并逐场结算，返回本次实际结拍的场次数。
func (s *SettleService) SettleDueBatch(ctx context.Context, batchSize int) (int, error) {
	ids, err := s.settle.FindDueAuctionIDs(ctx, batchSize)
	if err != nil {
		return 0, err
	}

	settledCount := 0
	for _, id := range ids {
		res, err := s.SettleOne(ctx, id)
		if err != nil {
			slog.Error("settle auction failed", "auction_id", id, "error", err)
			continue
		}
		if res.Settled {
			settledCount++
		}
	}
	return settledCount, nil
}

func (s *SettleService) SettleOne(ctx context.Context, auctionID uint64) (*model.SettleResult, error) {
	res, err := s.settle.SettleAuction(ctx, auctionID)
	if err != nil {
		metrics.WorkerSettlementsTotal.WithLabelValues("error").Inc()
		return nil, err
	}
	if !res.Settled {
		metrics.WorkerSettlementsTotal.WithLabelValues("noop").Inc()
		return res, nil
	}

	switch res.Outcome {
	case model.AuctionStatusSold:
		metrics.WorkerSettlementsTotal.WithLabelValues("sold").Inc()
	case model.AuctionStatusUnsold:
		metrics.WorkerSettlementsTotal.WithLabelValues("unsold").Inc()
	}

	// 结拍事务提交后：失效详情缓存 + ZREM 移出在拍热榜 + Fast-Path 广播终态事件。
	if s.cache != nil {
		if invErr := s.cache.InvalidateDetail(ctx, auctionID); invErr != nil {
			slog.Warn("failed to invalidate auction detail cache after settlement", "auction_id", auctionID, "error", invErr)
		}
		if remErr := s.cache.RemoveFromHotRank(ctx, auctionID); remErr != nil {
			slog.Warn("failed to remove settled auction from hot rank", "auction_id", auctionID, "error", remErr)
		}
	}

	if s.publisher != nil && res.Event != nil {
		if pubErr := s.publisher.PublishAuctionEvent(ctx, res.Event); pubErr != nil {
			// 发布失败也不影响已提交的结拍事务，Outbox 补发循环会自动兜底。
			slog.Warn("fast-path settlement event publish failed, outbox will replay",
				"auction_id", auctionID,
				"seq", res.Event.Seq,
				"error", pubErr,
			)
		}
	}

	slog.Info("auction settled", "auction_id", auctionID, "outcome", res.Outcome)
	return res, nil
}
