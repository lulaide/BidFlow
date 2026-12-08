package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"bidflow/internal/model"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const AuctionEventsChannel = "bidflow:events"

// EventStore 负责管理 auction_events 表的 Outbox 发布状态、多 Worker 租约抢占及 SSE 断点重放查询。
type EventStore struct {
	db *gorm.DB
}

func NewEventStore(db *gorm.DB) *EventStore {
	return &EventStore{db: db}
}

func (s *EventStore) MarkPublished(ctx context.Context, eventID uint64) error {
	now, err := UTCNow(ctx, s.db)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).
		Model(&model.AuctionEvent{}).
		Where("id = ? AND published_at IS NULL", eventID).
		Updates(map[string]any{
			"published_at": now,
			"lease_until":  nil,
		}).Error
}

// ClaimUnpublished 使用 MySQL 8 FOR UPDATE SKIP LOCKED 原子抢占超过宽限期仍未发布的 Outbox 事件。
// 多 Worker 并行运行时互不阻塞、互不重复抢占同一批事件。
func (s *EventStore) ClaimUnpublished(
	ctx context.Context,
	gracePeriod time.Duration,
	leaseDuration time.Duration,
	limit int,
) ([]model.AuctionEvent, error) {
	if limit <= 0 {
		limit = 50
	}

	var claimed []model.AuctionEvent
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now, err := UTCNow(ctx, tx)
		if err != nil {
			return err
		}
		eligibleBefore := now.Add(-gracePeriod)
		leaseUntil := now.Add(leaseDuration)

		if err := tx.Clauses(clause.Locking{
			Strength: "UPDATE",
			Options:  "SKIP LOCKED",
		}).
			Where("published_at IS NULL AND created_at <= ? AND (lease_until IS NULL OR lease_until < ?)",
				eligibleBefore, now).
			Order("id ASC").
			Limit(limit).
			Find(&claimed).Error; err != nil {
			return fmt.Errorf("claim unpublished events: %w", err)
		}

		if len(claimed) == 0 {
			return nil
		}

		ids := make([]uint64, 0, len(claimed))
		for _, ev := range claimed {
			ids = append(ids, ev.ID)
		}
		if err := tx.Model(&model.AuctionEvent{}).
			Where("id IN ?", ids).
			Update("lease_until", leaseUntil).Error; err != nil {
			return fmt.Errorf("update event lease_until: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

// ListEventsAfter 供 SSE 断线续传与跳号补洞按 seq 升序回查事件流。
func (s *EventStore) ListEventsAfter(ctx context.Context, auctionID, afterSeq uint64, limit int) ([]model.AuctionEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	var events []model.AuctionEvent
	if err := s.db.WithContext(ctx).
		Where("auction_id = ? AND seq > ?", auctionID, afterSeq).
		Order("seq ASC").
		Limit(limit).
		Find(&events).Error; err != nil {
		return nil, fmt.Errorf("list auction events after seq %d: %w", afterSeq, err)
	}
	return events, nil
}

// RedisEventBus 通过 Redis Pub/Sub 向所有 API 实例广播已提交事件，并在成功后回写 published_at。
type RedisEventBus struct {
	rdb    *redis.Client
	events *EventStore
}

func NewRedisEventBus(rdb *redis.Client, events *EventStore) *RedisEventBus {
	return &RedisEventBus{
		rdb:    rdb,
		events: events,
	}
}

func (b *RedisEventBus) PublishAuctionEvent(ctx context.Context, ev *model.AuctionEvent) error {
	if b == nil || b.rdb == nil || ev == nil {
		return nil
	}
	msg := model.PubSubEventMessage{
		AuctionID: ev.AuctionID,
		Seq:       ev.Seq,
		EventType: ev.EventType,
		Payload:   ev.Payload,
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal pubsub event: %w", err)
	}
	if err := b.rdb.Publish(ctx, AuctionEventsChannel, raw).Err(); err != nil {
		return fmt.Errorf("redis publish event: %w", err)
	}
	if b.events != nil && ev.ID > 0 {
		// 即使回写 published_at 偶发失败，下游 SSE Hub 也会按 seq 去重，完全幂等。
		_ = b.events.MarkPublished(ctx, ev.ID)
	}
	return nil
}
