package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bidflow/internal/model"
	"bidflow/internal/store"
)

const (
	MaxAuctionImageBytes int64 = 5 << 20 // 5 MiB
	MaxAvatarBytes       int64 = 2 << 20 // 2 MiB
)

var allowedImageExt = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

type MediaService struct {
	users   *store.UserStore
	objects store.ObjectStore
}

func NewMediaService(users *store.UserStore, objects store.ObjectStore) *MediaService {
	return &MediaService{
		users:   users,
		objects: objects,
	}
}

func (s *MediaService) Upload(
	ctx context.Context,
	userID uint64,
	purpose model.MediaPurpose,
	reader io.Reader,
) (*model.MediaUploadResult, error) {
	var maxBytes int64
	var prefix string
	switch purpose {
	case model.MediaPurposeAuctionImage:
		maxBytes = MaxAuctionImageBytes
		prefix = "auctions"
	case model.MediaPurposeAvatar:
		maxBytes = MaxAvatarBytes
		prefix = "avatars"
	default:
		return nil, fmt.Errorf("%w: purpose must be AUCTION_IMAGE or AVATAR", model.ErrInvalidInput)
	}

	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read uploaded file: %w", err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: empty file", model.ErrInvalidInput)
	}
	if int64(len(data)) > maxBytes {
		return nil, model.ErrFileTooLarge
	}

	// Sniff actual magic bytes instead of trusting client Content-Type or filename extension.
	detectedType := http.DetectContentType(data)
	ext, ok := allowedImageExt[detectedType]
	if !ok {
		return nil, fmt.Errorf("%w: got %s (allowed: jpeg, png, webp)", model.ErrUnsupportedMediaType, detectedType)
	}

	id, err := newULID()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	objectKey := fmt.Sprintf("media/%s/%04d/%02d/%s%s", prefix, now.Year(), int(now.Month()), strings.ToLower(id), ext)

	if err := s.objects.PutObject(ctx, objectKey, detectedType, data); err != nil {
		return nil, err
	}

	obj := &model.MediaObject{
		ObjectKey:   objectKey,
		OwnerUserID: userID,
		Purpose:     purpose,
		ContentType: detectedType,
		SizeBytes:   uint64(len(data)),
		Status:      model.MediaStatusPending,
	}
	if err := s.users.CreateMediaObject(ctx, obj); err != nil {
		_ = s.objects.DeleteObject(context.Background(), objectKey)
		return nil, err
	}

	return &model.MediaUploadResult{
		ID:          strconv.FormatUint(obj.ID, 10),
		ObjectKey:   obj.ObjectKey,
		URL:         "/media/" + obj.ObjectKey,
		Purpose:     obj.Purpose,
		ContentType: obj.ContentType,
		SizeBytes:   obj.SizeBytes,
	}, nil
}
