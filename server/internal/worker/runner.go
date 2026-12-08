package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"bidflow/internal/metrics"
	"bidflow/internal/service"
	"bidflow/internal/store"
)

type Options struct {
	SettleInterval   time.Duration
	OutboxInterval   time.Duration
	OutboxGrace      time.Duration
	OutboxLease      time.Duration
	MediaGCInterval  time.Duration
	MediaGCMaxAge    time.Duration
	BatchSize        int
}

func DefaultOptions() Options {
	return Options{
		SettleInterval:  1 * time.Second,
		OutboxInterval:  1 * time.Second,
		OutboxGrace:     1 * time.Second,
		OutboxLease:     10 * time.Second,
		MediaGCInterval: 10 * time.Minute,
		MediaGCMaxAge:   24 * time.Hour,
		BatchSize:       50,
	}
}

// Runner 统一调度 Worker 的三个轻量后台循环：到期结拍、Outbox 兜底补发与孤儿媒体 GC。
type Runner struct {
	settle    *service.SettleService
	events    *store.EventStore
	publisher service.EventPublisher
	mediaGC   *service.MediaGCService
	opts      Options
}

func NewRunner(
	settle *service.SettleService,
	events *store.EventStore,
	publisher service.EventPublisher,
	mediaGC *service.MediaGCService,
	opts Options,
) *Runner {
	defaults := DefaultOptions()
	if opts.SettleInterval <= 0 {
		opts.SettleInterval = defaults.SettleInterval
	}
	if opts.OutboxInterval <= 0 {
		opts.OutboxInterval = defaults.OutboxInterval
	}
	if opts.OutboxGrace <= 0 {
		opts.OutboxGrace = defaults.OutboxGrace
	}
	if opts.OutboxLease <= 0 {
		opts.OutboxLease = defaults.OutboxLease
	}
	if opts.MediaGCInterval <= 0 {
		opts.MediaGCInterval = defaults.MediaGCInterval
	}
	if opts.MediaGCMaxAge <= 0 {
		opts.MediaGCMaxAge = defaults.MediaGCMaxAge
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = defaults.BatchSize
	}

	return &Runner{
		settle:    settle,
		events:    events,
		publisher: publisher,
		mediaGC:   mediaGC,
		opts:      opts,
	}
}

// Run 启动三个独立定时循环，直到 ctx 被取消并等待所有循环优雅退出。
func (r *Runner) Run(ctx context.Context) {
	var wg sync.WaitGroup

	wg.Add(3)
	go func() {
		defer wg.Done()
		r.runLoop(ctx, "settlement", r.opts.SettleInterval, func(runCtx context.Context) {
			if _, err := r.settle.SettleDueBatch(runCtx, r.opts.BatchSize); err != nil {
				slog.Error("settlement batch failed", "error", err)
			}
		})
	}()

	go func() {
		defer wg.Done()
		r.runLoop(ctx, "outbox_replay", r.opts.OutboxInterval, func(runCtx context.Context) {
			if _, err := r.ReplayOutboxOnce(runCtx); err != nil {
				slog.Error("outbox replay batch failed", "error", err)
			}
		})
	}()

	go func() {
		defer wg.Done()
		r.runLoop(ctx, "media_gc", r.opts.MediaGCInterval, func(runCtx context.Context) {
			if r.mediaGC == nil {
				return
			}
			deleted, err := r.mediaGC.RunOnce(runCtx, r.opts.MediaGCMaxAge, r.opts.BatchSize)
			if err != nil {
				slog.Error("media gc batch failed", "error", err)
			} else if deleted > 0 {
				slog.Info("media gc cleaned orphaned files", "deleted", deleted)
			}
		})
	}()

	wg.Wait()
}

// ReplayOutboxOnce 抢占超过宽限期仍未发布的事件并补发至 Redis Pub/Sub（兜底扛住 Fast-Path 失败或 Redis 闪断）。
func (r *Runner) ReplayOutboxOnce(ctx context.Context) (int, error) {
	if r.events == nil || r.publisher == nil {
		return 0, nil
	}
	claimed, err := r.events.ClaimUnpublished(ctx, r.opts.OutboxGrace, r.opts.OutboxLease, r.opts.BatchSize)
	if err != nil {
		return 0, err
	}

	replayed := 0
	for i := range claimed {
		ev := &claimed[i]
		if err := r.publisher.PublishAuctionEvent(ctx, ev); err != nil {
			slog.Warn("outbox replay publish failed, will retry after lease",
				"event_id", ev.ID,
				"auction_id", ev.AuctionID,
				"seq", ev.Seq,
				"error", err,
			)
			continue
		}
		replayed++
		metrics.WorkerOutboxReplayedTotal.Inc()
	}
	return replayed, nil
}

func (r *Runner) runLoop(ctx context.Context, name string, interval time.Duration, fn func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	slog.Info("worker loop started", "loop", name, "interval", interval.String())
	for {
		select {
		case <-ctx.Done():
			slog.Info("worker loop stopped", "loop", name)
			return
		case <-ticker.C:
			tickCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			fn(tickCtx)
			cancel()
		}
	}
}
