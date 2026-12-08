package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"bidflow/internal/model"
	"bidflow/internal/store"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

const (
	minAuctionDuration   = 10 * time.Second
	maxAuctionDuration   = 30 * 24 * time.Hour
	defaultMaxExtendSpan = 5 * time.Minute
)

type AuctionService struct {
	db       *gorm.DB
	auctions *store.AuctionStore
	cache    *store.AuctionCache
	sf       singleflight.Group
	// public_id -> 内部 uint64 id 映射不可变，常驻进程内存避免热点读额外查库。
	idCache sync.Map
}

func NewAuctionService(db *gorm.DB, auctions *store.AuctionStore, cache *store.AuctionCache) *AuctionService {
	return &AuctionService{
		db:       db,
		auctions: auctions,
		cache:    cache,
	}
}

type CreateAuctionInput struct {
	Title           string
	Description     string
	CoverMediaID    *uint64
	StartPrice      int64
	MinIncrement    int64
	StartsAt        *time.Time
	EndAt           time.Time
	EnableAntiSnipe bool
	MaxExtendSec    int64
}

// ResolvePublicID 将对外 26 位 ULID public_id 转为内部主键 ID（永不暴露自增主键）。
// 命中内存缓存直接返回；未命中时经由短 TTL 空值缓存 + singleflight 防穿透查库。
func (s *AuctionService) ResolvePublicID(ctx context.Context, publicID string) (uint64, error) {
	key := strings.TrimSpace(publicID)
	if len(key) != 26 {
		return 0, model.ErrNotFound
	}
	if cached, ok := s.idCache.Load(key); ok {
		return cached.(uint64), nil
	}
	if s.cache != nil && s.cache.IsPublicIDNotFound(ctx, key) {
		return 0, model.ErrNotFound
	}
	val, err, _ := s.sf.Do("pub:"+key, func() (any, error) {
		id, err := s.auctions.ResolveIDByPublicID(ctx, key)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) && s.cache != nil {
				_ = s.cache.SetPublicIDNotFound(ctx, key)
			}
			return uint64(0), err
		}
		s.idCache.Store(key, id)
		return id, nil
	})
	if err != nil {
		return 0, err
	}
	return val.(uint64), nil
}

func (s *AuctionService) CreateAuction(ctx context.Context, sellerID uint64, in CreateAuctionInput) (*model.AuctionDetailSnapshot, error) {
	title := strings.TrimSpace(in.Title)
	desc := strings.TrimSpace(in.Description)
	if len([]rune(title)) < 2 || len([]rune(title)) > 160 {
		return nil, fmt.Errorf("%w: title must be 2-160 characters", model.ErrInvalidInput)
	}
	if len([]rune(desc)) > 5000 {
		return nil, fmt.Errorf("%w: description too long", model.ErrInvalidInput)
	}
	if in.StartPrice <= 0 {
		return nil, fmt.Errorf("%w: start_price must be positive", model.ErrInvalidInput)
	}
	if in.MinIncrement <= 0 {
		return nil, fmt.Errorf("%w: min_increment must be positive", model.ErrInvalidInput)
	}

	now, err := store.UTCNow(ctx, s.db)
	if err != nil {
		return nil, err
	}

	startsAt := now
	if in.StartsAt != nil {
		startsAt = in.StartsAt.UTC()
	}
	endAt := in.EndAt.UTC()

	duration := endAt.Sub(startsAt)
	if duration < minAuctionDuration || duration > maxAuctionDuration {
		return nil, fmt.Errorf("%w: auction duration must be between 10s and 30 days", model.ErrInvalidInput)
	}
	if !endAt.After(now) {
		return nil, fmt.Errorf("%w: end_at must be in the future", model.ErrInvalidInput)
	}

	maxEndAt := endAt
	if in.EnableAntiSnipe {
		extendSpan := defaultMaxExtendSpan
		if in.MaxExtendSec > 0 {
			extendSpan = time.Duration(in.MaxExtendSec) * time.Second
			if extendSpan > time.Hour {
				extendSpan = time.Hour
			}
		}
		maxEndAt = endAt.Add(extendSpan)
	}

	publicID, err := newULID()
	if err != nil {
		return nil, err
	}

	auction := &model.Auction{
		PublicID:     publicID,
		SellerID:     sellerID,
		Title:        title,
		Description:  desc,
		CoverMediaID: in.CoverMediaID,
		StartPrice:   in.StartPrice,
		MinIncrement: in.MinIncrement,
		CurrentPrice: 0,
		Status:       model.AuctionStatusOpen,
		StartsAt:     startsAt,
		EndAt:        endAt,
		MaxEndAt:     maxEndAt,
	}

	if err := s.auctions.CreateAuction(ctx, auction); err != nil {
		return nil, err
	}
	s.idCache.Store(auction.PublicID, auction.ID)

	return s.auctions.GetAuctionDetailSnapshot(ctx, auction.ID, 50)
}

func (s *AuctionService) ListAuctions(ctx context.Context, filter store.ListAuctionsFilter) ([]model.AuctionSummary, int64, time.Time, error) {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 20
	}
	if filter.PageSize > 50 {
		filter.PageSize = 50
	}
	return s.auctions.ListAuctions(ctx, filter)
}

// GetDetail 基于 Cache-Aside + singleflight 防缓存击穿 + 短 TTL 空值防穿透提供拍品详情首屏。
func (s *AuctionService) GetDetail(ctx context.Context, auctionID uint64) (*model.AuctionDetailSnapshot, error) {
	if auctionID == 0 {
		return nil, model.ErrNotFound
	}

	if s.cache != nil {
		snap, hit, err := s.cache.GetDetail(ctx, auctionID)
		if hit {
			if errors.Is(err, model.ErrNotFound) {
				return nil, model.ErrNotFound
			}
			return snap, nil
		}
		if err != nil {
			slog.Warn("auction detail cache read degraded", "auction_id", auctionID, "error", err)
		}
	}

	sfKey := fmt.Sprintf("detail:%d", auctionID)
	val, err, _ := s.sf.Do(sfKey, func() (any, error) {
		snap, err := s.auctions.GetAuctionDetailSnapshot(ctx, auctionID, 50)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) && s.cache != nil {
				_ = s.cache.SetDetailNotFound(ctx, auctionID)
			}
			return nil, err
		}
		if s.cache != nil {
			if cacheErr := s.cache.SetDetail(ctx, auctionID, snap); cacheErr != nil {
				slog.Warn("auction detail cache write failed", "auction_id", auctionID, "error", cacheErr)
			}
		}
		return snap, nil
	})
	if err != nil {
		return nil, err
	}

	// 返回浅拷贝，避免并发共享同一 singleflight 结果的调用方互相修改字段。
	copied := *(val.(*model.AuctionDetailSnapshot))
	return &copied, nil
}

func (s *AuctionService) GetHotAuctions(ctx context.Context, limit int) ([]model.AuctionSummary, time.Time, string, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 20 {
		limit = 20
	}

	if s.cache != nil {
		ids, hit, err := s.cache.TopHotAuctionIDs(ctx, limit)
		if err != nil {
			slog.Warn("hot rank zset read degraded", "error", err)
		} else if hit && len(ids) > 0 {
			items, staleIDs, now, dbErr := s.auctions.GetLiveAuctionSummariesByIDs(ctx, ids)
			if dbErr != nil {
				return nil, time.Time{}, "", dbErr
			}
			for _, staleID := range staleIDs {
				_ = s.cache.RemoveFromHotRank(ctx, staleID)
			}
			if len(items) > 0 {
				return items, now, "redis_zset", nil
			}
		}
	}

	type hotResult struct {
		items []model.AuctionSummary
		now   time.Time
	}

	val, err, _ := s.sf.Do(fmt.Sprintf("hot:%d", limit), func() (any, error) {
		items, now, err := s.auctions.GetHotAuctionsFallback(ctx, limit)
		if err != nil {
			return nil, err
		}
		if s.cache != nil && len(items) > 0 {
			entries := make([]redis.Z, 0, len(items))
			for _, item := range items {
				if item.BidCount == 0 {
					continue
				}
				entries = append(entries, redis.Z{
					Score:  float64(item.BidCount),
					Member: strconv.FormatUint(item.InternalID, 10),
				})
			}
			if len(entries) > 0 {
				_ = s.cache.SeedHotRank(ctx, entries)
			}
		}
		return hotResult{items: items, now: now}, nil
	})
	if err != nil {
		return nil, time.Time{}, "", err
	}
	res := val.(hotResult)
	return res.items, res.now, "mysql_fallback", nil
}

func (s *AuctionService) GetPriceCurve(ctx context.Context, auctionID uint64, throughSeq uint64) ([]model.PriceCurvePoint, error) {
	if auctionID == 0 {
		return nil, model.ErrNotFound
	}
	return s.auctions.GetPriceCurve(ctx, auctionID, throughSeq)
}

func (s *AuctionService) ListMyAuctions(ctx context.Context, userID uint64) ([]model.AuctionSummary, error) {
	return s.auctions.ListMyAuctions(ctx, userID, 50)
}

func (s *AuctionService) ListMyBids(ctx context.Context, userID uint64) ([]model.MyBidItem, error) {
	return s.auctions.ListMyBids(ctx, userID, 100)
}

func (s *AuctionService) ListMyOrders(ctx context.Context, userID uint64) ([]model.OrderItem, error) {
	return s.auctions.ListMyOrders(ctx, userID, 100)
}

func ParseUint64ID(raw string) (uint64, error) {
	id, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil || id == 0 {
		return 0, model.ErrInvalidInput
	}
	return id, nil
}
