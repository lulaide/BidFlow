package sse

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"bidflow/internal/metrics"
	"bidflow/internal/model"
	"bidflow/internal/store"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

const (
	defaultSubscriberBuffer = 64
	maxGapFillBatch         = 200
)

// Frame 表示一条可直接写入 SSE 响应流的标准事件帧。
type Frame struct {
	ID    string
	Seq   uint64
	Event string
	Data  []byte
}

// Subscriber 代表本机单个浏览器 SSE 连接，自带固定容量的有界队列防止慢消费者打爆内存。
type Subscriber struct {
	auctionID uint64
	ch        chan Frame
	closed    atomic.Bool
	closeOnce sync.Once
}

func newSubscriber(auctionID uint64, bufSize int) *Subscriber {
	if bufSize <= 0 {
		bufSize = defaultSubscriberBuffer
	}
	return &Subscriber{
		auctionID: auctionID,
		ch:        make(chan Frame, bufSize),
	}
}

func (s *Subscriber) C() <-chan Frame {
	return s.ch
}

func (s *Subscriber) Close() {
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		close(s.ch)
	})
}

// TrySend 非阻塞写入有界队列；队列满说明客户端消费过慢，直接断开连接让客户端重连重同步。
func (s *Subscriber) TrySend(frame Frame) bool {
	if s.closed.Load() {
		return false
	}
	select {
	case s.ch <- frame:
		return true
	default:
		metrics.SSEDroppedClientsTotal.Inc()
		s.Close()
		return false
	}
}

// Hub 维护单台 API 实例上的场次订阅房间、有界分发、Redis Pub/Sub 监听以及 singleflight 跳号补洞。
type Hub struct {
	events     *store.EventStore
	bufferSize int

	mu      sync.RWMutex
	rooms   map[uint64]map[*Subscriber]struct{}
	lastSeq map[uint64]uint64

	sf singleflight.Group
}

func NewHub(events *store.EventStore) *Hub {
	return NewHubWithBuffer(events, defaultSubscriberBuffer)
}

func NewHubWithBuffer(events *store.EventStore, bufferSize int) *Hub {
	if bufferSize <= 0 {
		bufferSize = defaultSubscriberBuffer
	}
	return &Hub{
		events:     events,
		bufferSize: bufferSize,
		rooms:      make(map[uint64]map[*Subscriber]struct{}),
		lastSeq:    make(map[uint64]uint64),
	}
}

// Subscribe 登记本机订阅者到指定场次房间（SSE Handler 必须先登记再从 MySQL 补发，避免窗口丢帧）。
func (h *Hub) Subscribe(auctionID uint64) *Subscriber {
	sub := newSubscriber(auctionID, h.bufferSize)
	h.mu.Lock()
	room, ok := h.rooms[auctionID]
	if !ok {
		room = make(map[*Subscriber]struct{})
		h.rooms[auctionID] = room
	}
	room[sub] = struct{}{}
	h.mu.Unlock()

	metrics.SSEActiveConnections.Inc()
	return sub
}

func (h *Hub) Unsubscribe(auctionID uint64, sub *Subscriber) {
	if sub == nil {
		return
	}
	removed := false
	h.mu.Lock()
	if room, ok := h.rooms[auctionID]; ok {
		if _, exists := room[sub]; exists {
			delete(room, sub)
			removed = true
		}
		if len(room) == 0 {
			delete(h.rooms, auctionID)
			delete(h.lastSeq, auctionID)
		}
	}
	h.mu.Unlock()

	sub.Close()
	if removed {
		metrics.SSEActiveConnections.Dec()
	}
}

// CloseAll 在优雅停机时主动关闭本机所有 SSE 连接，确保 http.Server.Shutdown 立即完成。
func (h *Hub) CloseAll() {
	h.mu.Lock()
	all := make([]*Subscriber, 0)
	for _, room := range h.rooms {
		for sub := range room {
			all = append(all, sub)
		}
	}
	clear(h.rooms)
	clear(h.lastSeq)
	h.mu.Unlock()

	for _, sub := range all {
		sub.Close()
		metrics.SSEActiveConnections.Dec()
	}
}

// Dispatch 处理来自 Redis Pub/Sub 的单条场次事件：仅推送给本机有订阅者的场次，
// 自动按 seq 去重；若检测到跳号，使用 singleflight 合并回库补齐缺失区间。
func (h *Hub) Dispatch(ctx context.Context, msg model.PubSubEventMessage) {
	h.mu.RLock()
	room := h.rooms[msg.AuctionID]
	hasSubs := len(room) > 0
	prevSeq := h.lastSeq[msg.AuctionID]
	h.mu.RUnlock()

	if !hasSubs {
		return
	}

	// 重复投递（例如 Fast-Path 与 Outbox 重叠）直接幂等忽略。
	if prevSeq > 0 && msg.Seq <= prevSeq {
		return
	}

	// 检测到 Redis Pub/Sub 跳号（丢包或乱序），使用 singleflight 按场次合并回源 MySQL 补洞。
	if prevSeq > 0 && msg.Seq > prevSeq+1 && h.events != nil {
		sfKey := fmt.Sprintf("gap:%d:%d", msg.AuctionID, prevSeq)
		val, err, _ := h.sf.Do(sfKey, func() (any, error) {
			return h.events.ListEventsAfter(ctx, msg.AuctionID, prevSeq, maxGapFillBatch)
		})
		if err != nil {
			slog.Warn("sse gap fill query failed, broadcasting resync",
				"auction_id", msg.AuctionID,
				"prev_seq", prevSeq,
				"incoming_seq", msg.Seq,
				"error", err,
			)
			h.broadcastResyncAuction(msg.AuctionID, "gap_fill_failed")
			return
		}
		missing := val.([]model.AuctionEvent)
		for _, ev := range missing {
			h.publishSequential(ev.AuctionID, Frame{
				ID:    strconv.FormatUint(ev.Seq, 10),
				Seq:   ev.Seq,
				Event: string(ev.EventType),
				Data:  ev.Payload,
			})
		}
		return
	}

	h.publishSequential(msg.AuctionID, Frame{
		ID:    strconv.FormatUint(msg.Seq, 10),
		Seq:   msg.Seq,
		Event: string(msg.EventType),
		Data:  msg.Payload,
	})
}

func (h *Hub) publishSequential(auctionID uint64, frame Frame) {
	h.mu.Lock()
	room := h.rooms[auctionID]
	if len(room) == 0 {
		h.mu.Unlock()
		return
	}
	if frame.Seq > 0 && frame.Seq <= h.lastSeq[auctionID] {
		h.mu.Unlock()
		return
	}
	if frame.Seq > h.lastSeq[auctionID] {
		h.lastSeq[auctionID] = frame.Seq
	}
	subs := make([]*Subscriber, 0, len(room))
	for sub := range room {
		subs = append(subs, sub)
	}
	h.mu.Unlock()

	for _, sub := range subs {
		if !sub.TrySend(frame) {
			h.Unsubscribe(auctionID, sub)
		}
	}
}

// BroadcastResync 向本机全部活跃连接发送重同步信号（例如 Redis 断线重连后）。
func (h *Hub) BroadcastResync(reason string) {
	data, _ := json.Marshal(map[string]string{"reason": reason})
	frame := Frame{Event: "resync", Data: data}

	h.mu.RLock()
	targets := make([]*Subscriber, 0)
	for _, room := range h.rooms {
		for sub := range room {
			targets = append(targets, sub)
		}
	}
	h.mu.RUnlock()

	for _, sub := range targets {
		if !sub.TrySend(frame) {
			h.Unsubscribe(sub.auctionID, sub)
		}
	}
}

func (h *Hub) broadcastResyncAuction(auctionID uint64, reason string) {
	data, _ := json.Marshal(map[string]string{"reason": reason})
	frame := Frame{Event: "resync", Data: data}

	h.mu.RLock()
	room := h.rooms[auctionID]
	targets := make([]*Subscriber, 0, len(room))
	for sub := range room {
		targets = append(targets, sub)
	}
	h.mu.RUnlock()

	for _, sub := range targets {
		if !sub.TrySend(frame) {
			h.Unsubscribe(auctionID, sub)
		}
	}
}

// RunRedisSubscriber 持续监听共享 Redis Pub/Sub 通道；断连后自动指数退避重连并广播 resync。
func (h *Hub) RunRedisSubscriber(ctx context.Context, rdb *redis.Client) {
	backoff := 500 * time.Millisecond
	reconnecting := false

	for {
		if ctx.Err() != nil {
			return
		}

		pubsub := rdb.Subscribe(ctx, store.AuctionEventsChannel)
		if _, err := pubsub.Receive(ctx); err != nil {
			_ = pubsub.Close()
			if ctx.Err() != nil {
				return
			}
			slog.Warn("redis pubsub subscribe failed, retrying", "error", err, "backoff", backoff.String())
			reconnecting = true
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				if backoff < 3*time.Second {
					backoff *= 2
				}
			}
			continue
		}

		backoff = 500 * time.Millisecond
		if reconnecting {
			slog.Info("redis pubsub reconnected, broadcasting resync to local sse clients")
			h.BroadcastResync("redis_reconnected")
			reconnecting = false
		}

		ch := pubsub.Channel()
		disconnected := false
		for !disconnected {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return
			case raw, ok := <-ch:
				if !ok {
					disconnected = true
					break
				}
				var msg model.PubSubEventMessage
				if err := json.Unmarshal([]byte(raw.Payload), &msg); err != nil {
					slog.Warn("invalid pubsub event payload", "error", err)
					continue
				}
				h.Dispatch(ctx, msg)
			}
		}

		_ = pubsub.Close()
		reconnecting = true
	}
}
