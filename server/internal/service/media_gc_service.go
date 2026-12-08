package service

import (
	"context"
	"log/slog"
	"time"

	"bidflow/internal/metrics"
	"bidflow/internal/store"
)

type MediaGCService struct {
	gcStore *store.MediaGCStore
	objects store.ObjectStore
}

func NewMediaGCService(gcStore *store.MediaGCStore, objects store.ObjectStore) *MediaGCService {
	return &MediaGCService{
		gcStore: gcStore,
		objects: objects,
	}
}

// RunOnce 清理超过 olderThan 仍处于 PENDING 的孤儿媒体：先删 SeaweedFS 物理对象，再删数据库记录。
func (s *MediaGCService) RunOnce(ctx context.Context, olderThan time.Duration, batchSize int) (int, error) {
	items, err := s.gcStore.FindStalePendingMedia(ctx, olderThan, batchSize)
	if err != nil {
		return 0, err
	}

	deleted := 0
	for _, item := range items {
		if err := s.objects.DeleteObject(ctx, item.ObjectKey); err != nil {
			slog.Warn("media gc failed to delete s3 object", "media_id", item.ID, "key", item.ObjectKey, "error", err)
			continue
		}
		ok, err := s.gcStore.DeletePendingByID(ctx, item.ID)
		if err != nil {
			slog.Warn("media gc failed to delete db row", "media_id", item.ID, "error", err)
			continue
		}
		if ok {
			deleted++
			metrics.WorkerMediaGCDeletedTotal.Inc()
		}
	}
	return deleted, nil
}
