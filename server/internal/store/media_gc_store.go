package store

import (
	"context"
	"fmt"
	"time"

	"bidflow/internal/model"
	"gorm.io/gorm"
)

type MediaGCStore struct {
	db *gorm.DB
}

func NewMediaGCStore(db *gorm.DB) *MediaGCStore {
	return &MediaGCStore{db: db}
}

// FindStalePendingMedia 利用 idx_media_objects_gc (status, created_at) 捞取超时未绑定的孤儿媒体记录。
func (s *MediaGCStore) FindStalePendingMedia(ctx context.Context, olderThan time.Duration, limit int) ([]model.MediaObject, error) {
	if limit <= 0 {
		limit = 50
	}
	now, err := UTCNow(ctx, s.db)
	if err != nil {
		return nil, err
	}
	cutoff := now.Add(-olderThan)

	var items []model.MediaObject
	if err := s.db.WithContext(ctx).
		Where("status = ? AND created_at < ?", model.MediaStatusPending, cutoff).
		Order("created_at ASC, id ASC").
		Limit(limit).
		Find(&items).Error; err != nil {
		return nil, fmt.Errorf("find stale pending media: %w", err)
	}
	return items, nil
}

// DeletePendingByID 仅在记录仍为 PENDING 时删除，避免误删并发刚刚完成绑定的媒体。
func (s *MediaGCStore) DeletePendingByID(ctx context.Context, id uint64) (bool, error) {
	res := s.db.WithContext(ctx).
		Where("id = ? AND status = ?", id, model.MediaStatusPending).
		Delete(&model.MediaObject{})
	if res.Error != nil {
		return false, fmt.Errorf("delete pending media %d: %w", id, res.Error)
	}
	return res.RowsAffected > 0, nil
}
