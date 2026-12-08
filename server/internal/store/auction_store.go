package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bidflow/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AuctionStore struct {
	db *gorm.DB
}

func NewAuctionStore(db *gorm.DB) *AuctionStore {
	return &AuctionStore{db: db}
}

type ListAuctionsFilter struct {
	Status   string // ALL, LIVE, UPCOMING, ENDED
	Query    string
	Page     int
	PageSize int
}

func (s *AuctionStore) ResolveIDByPublicID(ctx context.Context, publicID string) (uint64, error) {
	if len(publicID) != 26 {
		return 0, model.ErrNotFound
	}
	var id uint64
	err := s.db.WithContext(ctx).
		Model(&model.Auction{}).
		Select("id").
		Where("public_id = ?", publicID).
		Take(&id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, model.ErrNotFound
		}
		return 0, fmt.Errorf("resolve auction public_id: %w", err)
	}
	return id, nil
}

func (s *AuctionStore) CreateAuction(ctx context.Context, auction *model.Auction) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if auction.CoverMediaID != nil {
			var media model.MediaObject
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&media, *auction.CoverMediaID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return model.ErrMediaNotOwned
				}
				return fmt.Errorf("lock cover media: %w", err)
			}
			if media.OwnerUserID != auction.SellerID || media.Purpose != model.MediaPurposeAuctionImage {
				return model.ErrMediaNotOwned
			}
			if media.Status != model.MediaStatusAttached {
				if err := tx.Model(&media).Update("status", model.MediaStatusAttached).Error; err != nil {
					return fmt.Errorf("attach cover media: %w", err)
				}
			}
		}

		if err := tx.Create(auction).Error; err != nil {
			return fmt.Errorf("insert auction: %w", err)
		}
		return nil
	})
}

func (s *AuctionStore) ListAuctions(ctx context.Context, filter ListAuctionsFilter) ([]model.AuctionSummary, int64, time.Time, error) {
	now, err := UTCNow(ctx, s.db)
	if err != nil {
		return nil, 0, time.Time{}, err
	}

	q := s.db.WithContext(ctx).Model(&model.Auction{})
	switch strings.ToUpper(filter.Status) {
	case "LIVE":
		q = q.Where("status = ? AND starts_at <= ? AND end_at > ?", model.AuctionStatusOpen, now, now)
	case "UPCOMING":
		q = q.Where("status = ? AND starts_at > ?", model.AuctionStatusOpen, now)
	case "ENDED":
		q = q.Where("status IN ? OR (status = ? AND end_at <= ?)",
			[]model.AuctionStatus{model.AuctionStatusSold, model.AuctionStatusUnsold},
			model.AuctionStatusOpen, now)
	}

	if kw := strings.TrimSpace(filter.Query); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("title LIKE ?", like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, time.Time{}, fmt.Errorf("count auctions: %w", err)
	}

	orderClause := "created_at DESC, id DESC"
	if strings.EqualFold(filter.Status, "UPCOMING") {
		orderClause = "starts_at ASC, id ASC"
	} else if strings.EqualFold(filter.Status, "LIVE") {
		orderClause = "end_at ASC, id ASC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	var rows []model.Auction
	if err := q.Order(orderClause).Limit(filter.PageSize).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, time.Time{}, fmt.Errorf("list auctions: %w", err)
	}

	summaries, err := s.hydrateAuctionSummaries(ctx, s.db, rows, now)
	if err != nil {
		return nil, 0, time.Time{}, err
	}
	return summaries, total, now, nil
}

// GetAuctionDetailSnapshot 在单个只读事务快照内同时读取场次与最近 50 笔出价，
// 确保 version、bid_count 与 recent_bids 处于同一一致性水位。
func (s *AuctionStore) GetAuctionDetailSnapshot(ctx context.Context, auctionID uint64, recentLimit int) (*model.AuctionDetailSnapshot, error) {
	if recentLimit <= 0 {
		recentLimit = 50
	}

	var snapshot *model.AuctionDetailSnapshot
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now, err := UTCNow(ctx, tx)
		if err != nil {
			return err
		}

		var auction model.Auction
		if err := tx.First(&auction, auctionID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return model.ErrNotFound
			}
			return fmt.Errorf("query auction: %w", err)
		}

		summaries, err := s.hydrateAuctionSummaries(ctx, tx, []model.Auction{auction}, now)
		if err != nil {
			return err
		}

		var bids []model.Bid
		if err := tx.Where("auction_id = ?", auctionID).
			Order("bid_seq DESC").
			Limit(recentLimit).
			Find(&bids).Error; err != nil {
			return fmt.Errorf("query recent bids: %w", err)
		}

		bidItems := make([]model.BidItem, 0, len(bids))
		for _, b := range bids {
			bidItems = append(bidItems, toBidItem(b, auction.PublicID))
		}

		snapshot = &model.AuctionDetailSnapshot{
			Auction:    summaries[0],
			RecentBids: bidItems,
			ServerNow:  now.Format(time.RFC3339Nano),
		}
		return nil
	}, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	return snapshot, nil
}

func (s *AuctionStore) GetPriceCurve(ctx context.Context, auctionID uint64, throughSeq uint64) ([]model.PriceCurvePoint, error) {
	var exists int64
	if err := s.db.WithContext(ctx).Model(&model.Auction{}).Where("id = ?", auctionID).Count(&exists).Error; err != nil {
		return nil, fmt.Errorf("check auction exists: %w", err)
	}
	if exists == 0 {
		return nil, model.ErrNotFound
	}

	q := s.db.WithContext(ctx).Where("auction_id = ?", auctionID)
	if throughSeq > 0 {
		q = q.Where("bid_seq <= ?", throughSeq)
	}

	var bids []model.Bid
	if err := q.Order("bid_seq ASC").Find(&bids).Error; err != nil {
		return nil, fmt.Errorf("query price curve: %w", err)
	}

	points := make([]model.PriceCurvePoint, 0, len(bids))
	for _, b := range bids {
		points = append(points, model.PriceCurvePoint{
			BidSeq:         b.BidSeq,
			Amount:         b.Amount,
			BidderPublicID: b.BidderPublicID,
			BidderNickname: b.BidderNicknameSnapshot,
			CreatedAt:      b.CreatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return points, nil
}

func (s *AuctionStore) GetHotAuctionsFallback(ctx context.Context, limit int) ([]model.AuctionSummary, time.Time, error) {
	now, err := UTCNow(ctx, s.db)
	if err != nil {
		return nil, time.Time{}, err
	}

	var rows []model.Auction
	if err := s.db.WithContext(ctx).
		Where("status = ? AND starts_at <= ? AND end_at > ?", model.AuctionStatusOpen, now, now).
		Order("bid_count DESC, updated_at DESC, id DESC").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, time.Time{}, fmt.Errorf("query hot auctions fallback: %w", err)
	}

	summaries, err := s.hydrateAuctionSummaries(ctx, s.db, rows, now)
	if err != nil {
		return nil, time.Time{}, err
	}
	return summaries, now, nil
}

// GetLiveAuctionSummariesByIDs 按 Redis ZSET 返回的顺序批量加载拍品，并剔除已结束的过期场次。
func (s *AuctionStore) GetLiveAuctionSummariesByIDs(ctx context.Context, orderedIDs []uint64) ([]model.AuctionSummary, []uint64, time.Time, error) {
	now, err := UTCNow(ctx, s.db)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	if len(orderedIDs) == 0 {
		return []model.AuctionSummary{}, nil, now, nil
	}

	var rows []model.Auction
	if err := s.db.WithContext(ctx).Where("id IN ?", orderedIDs).Find(&rows).Error; err != nil {
		return nil, nil, time.Time{}, fmt.Errorf("query auctions by ids: %w", err)
	}

	summaries, err := s.hydrateAuctionSummaries(ctx, s.db, rows, now)
	if err != nil {
		return nil, nil, time.Time{}, err
	}

	byID := make(map[uint64]model.AuctionSummary, len(summaries))
	for _, item := range summaries {
		byID[item.InternalID] = item
	}

	result := make([]model.AuctionSummary, 0, len(orderedIDs))
	staleIDs := make([]uint64, 0)
	for _, id := range orderedIDs {
		item, ok := byID[id]
		if !ok || item.DisplayStatus != model.DisplayStatusLive {
			staleIDs = append(staleIDs, id)
			continue
		}
		result = append(result, item)
	}
	return result, staleIDs, now, nil
}

func (s *AuctionStore) ListMyAuctions(ctx context.Context, sellerID uint64, limit int) ([]model.AuctionSummary, error) {
	now, err := UTCNow(ctx, s.db)
	if err != nil {
		return nil, err
	}
	var rows []model.Auction
	if err := s.db.WithContext(ctx).
		Where("seller_id = ?", sellerID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list my auctions: %w", err)
	}
	return s.hydrateAuctionSummaries(ctx, s.db, rows, now)
}

func (s *AuctionStore) ListMyBids(ctx context.Context, bidderID uint64, limit int) ([]model.MyBidItem, error) {
	now, err := UTCNow(ctx, s.db)
	if err != nil {
		return nil, err
	}
	var bids []model.Bid
	if err := s.db.WithContext(ctx).
		Where("bidder_id = ?", bidderID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&bids).Error; err != nil {
		return nil, fmt.Errorf("list my bids: %w", err)
	}
	if len(bids) == 0 {
		return []model.MyBidItem{}, nil
	}

	auctionIDs := make([]uint64, 0, len(bids))
	seen := make(map[uint64]struct{}, len(bids))
	for _, b := range bids {
		if _, ok := seen[b.AuctionID]; !ok {
			seen[b.AuctionID] = struct{}{}
			auctionIDs = append(auctionIDs, b.AuctionID)
		}
	}

	var auctions []model.Auction
	if err := s.db.WithContext(ctx).Where("id IN ?", auctionIDs).Find(&auctions).Error; err != nil {
		return nil, fmt.Errorf("load auctions for my bids: %w", err)
	}
	auctionMap := make(map[uint64]model.Auction, len(auctions))
	for _, a := range auctions {
		auctionMap[a.ID] = a
	}

	items := make([]model.MyBidItem, 0, len(bids))
	for _, b := range bids {
		a := auctionMap[b.AuctionID]
		isLeading := a.LeaderID != nil && *a.LeaderID == bidderID && b.Amount == a.CurrentPrice
		items = append(items, model.MyBidItem{
			ID:            strconv.FormatUint(b.ID, 10),
			AuctionID:     a.PublicID,
			AuctionTitle:  a.Title,
			BidSeq:        b.BidSeq,
			Amount:        b.Amount,
			CurrentPrice:  a.CurrentPrice,
			IsLeading:     isLeading,
			AuctionStatus: a.Status,
			DisplayStatus: model.DeriveDisplayStatus(a.Status, a.StartsAt, a.EndAt, now),
			CreatedAt:     b.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return items, nil
}

func (s *AuctionStore) ListMyOrders(ctx context.Context, userID uint64, limit int) ([]model.OrderItem, error) {
	var orders []model.Order
	if err := s.db.WithContext(ctx).
		Where("buyer_id = ? OR seller_id = ?", userID, userID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&orders).Error; err != nil {
		return nil, fmt.Errorf("list my orders: %w", err)
	}
	if len(orders) == 0 {
		return []model.OrderItem{}, nil
	}

	auctionIDs := make([]uint64, 0, len(orders))
	userIDs := make([]uint64, 0, len(orders)*2)
	for _, o := range orders {
		auctionIDs = append(auctionIDs, o.AuctionID)
		userIDs = append(userIDs, o.BuyerID, o.SellerID)
	}

	var auctions []model.Auction
	if err := s.db.WithContext(ctx).Where("id IN ?", auctionIDs).Find(&auctions).Error; err != nil {
		return nil, fmt.Errorf("load auctions for orders: %w", err)
	}
	auctionMap := make(map[uint64]model.Auction, len(auctions))
	mediaIDs := make([]uint64, 0, len(auctions))
	for _, a := range auctions {
		auctionMap[a.ID] = a
		if a.CoverMediaID != nil {
			mediaIDs = append(mediaIDs, *a.CoverMediaID)
		}
	}

	usersMap, avatarMediaIDs, err := loadUsersMap(ctx, s.db, userIDs)
	if err != nil {
		return nil, err
	}
	mediaIDs = append(mediaIDs, avatarMediaIDs...)
	mediaMap, err := loadMediaMap(ctx, s.db, mediaIDs)
	if err != nil {
		return nil, err
	}

	items := make([]model.OrderItem, 0, len(orders))
	for _, o := range orders {
		a := auctionMap[o.AuctionID]
		role := "BUYER"
		counterpartyID := o.SellerID
		if o.SellerID == userID {
			role = "SELLER"
			counterpartyID = o.BuyerID
		}
		items = append(items, model.OrderItem{
			ID:           strconv.FormatUint(o.ID, 10),
			AuctionID:    a.PublicID,
			AuctionTitle: a.Title,
			CoverURL:     mediaURLPtr(a.CoverMediaID, mediaMap),
			Role:         role,
			Counterparty: toPublicUser(usersMap[counterpartyID], mediaMap),
			FinalPrice:   o.FinalPrice,
			WinningBidID: strconv.FormatUint(o.WinningBidID, 10),
			CreatedAt:    o.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return items, nil
}

func (s *AuctionStore) hydrateAuctionSummaries(ctx context.Context, db *gorm.DB, rows []model.Auction, now time.Time) ([]model.AuctionSummary, error) {
	if len(rows) == 0 {
		return []model.AuctionSummary{}, nil
	}

	userIDs := make([]uint64, 0, len(rows)*2)
	mediaIDs := make([]uint64, 0, len(rows))
	for _, a := range rows {
		userIDs = append(userIDs, a.SellerID)
		if a.LeaderID != nil {
			userIDs = append(userIDs, *a.LeaderID)
		}
		if a.CoverMediaID != nil {
			mediaIDs = append(mediaIDs, *a.CoverMediaID)
		}
	}

	usersMap, avatarMediaIDs, err := loadUsersMap(ctx, db, userIDs)
	if err != nil {
		return nil, err
	}
	mediaIDs = append(mediaIDs, avatarMediaIDs...)
	mediaMap, err := loadMediaMap(ctx, db, mediaIDs)
	if err != nil {
		return nil, err
	}

	out := make([]model.AuctionSummary, 0, len(rows))
	for _, a := range rows {
		var leader *model.PublicUser
		if a.LeaderID != nil {
			if u, ok := usersMap[*a.LeaderID]; ok {
				pub := toPublicUser(u, mediaMap)
				leader = &pub
			}
		}

		out = append(out, model.AuctionSummary{
			InternalID:    a.ID,
			ID:            a.PublicID,
			Title:         a.Title,
			Description:   a.Description,
			CoverURL:      mediaURLPtr(a.CoverMediaID, mediaMap),
			Seller:        toPublicUser(usersMap[a.SellerID], mediaMap),
			StartPrice:    a.StartPrice,
			MinIncrement:  a.MinIncrement,
			CurrentPrice:  a.CurrentPrice,
			NextMinBid:    a.NextMinBid(),
			Leader:        leader,
			BidCount:      a.BidCount,
			Version:       a.Version,
			Status:        a.Status,
			DisplayStatus: model.DeriveDisplayStatus(a.Status, a.StartsAt, a.EndAt, now),
			StartsAt:      a.StartsAt.UTC().Format(time.RFC3339Nano),
			EndAt:         a.EndAt.UTC().Format(time.RFC3339Nano),
			MaxEndAt:      a.MaxEndAt.UTC().Format(time.RFC3339Nano),
			CreatedAt:     a.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return out, nil
}

func loadUsersMap(ctx context.Context, db *gorm.DB, ids []uint64) (map[uint64]model.User, []uint64, error) {
	unique := dedupUint64(ids)
	result := make(map[uint64]model.User, len(unique))
	if len(unique) == 0 {
		return result, nil, nil
	}

	var users []model.User
	if err := db.WithContext(ctx).Where("id IN ?", unique).Find(&users).Error; err != nil {
		return nil, nil, fmt.Errorf("batch load users: %w", err)
	}
	avatarMediaIDs := make([]uint64, 0, len(users))
	for _, u := range users {
		result[u.ID] = u
		if u.AvatarMediaID != nil {
			avatarMediaIDs = append(avatarMediaIDs, *u.AvatarMediaID)
		}
	}
	return result, avatarMediaIDs, nil
}

func loadMediaMap(ctx context.Context, db *gorm.DB, ids []uint64) (map[uint64]model.MediaObject, error) {
	unique := dedupUint64(ids)
	result := make(map[uint64]model.MediaObject, len(unique))
	if len(unique) == 0 {
		return result, nil
	}

	var objs []model.MediaObject
	if err := db.WithContext(ctx).Where("id IN ?", unique).Find(&objs).Error; err != nil {
		return nil, fmt.Errorf("batch load media objects: %w", err)
	}
	for _, m := range objs {
		result[m.ID] = m
	}
	return result, nil
}

func mediaURLPtr(mediaID *uint64, mediaMap map[uint64]model.MediaObject) *string {
	if mediaID == nil {
		return nil
	}
	m, ok := mediaMap[*mediaID]
	if !ok {
		return nil
	}
	url := "/media/" + m.ObjectKey
	return &url
}

func toPublicUser(u model.User, mediaMap map[uint64]model.MediaObject) model.PublicUser {
	return model.PublicUser{
		PublicID:  u.PublicID,
		Nickname:  u.Nickname,
		AvatarURL: mediaURLPtr(u.AvatarMediaID, mediaMap),
	}
}

func toBidItem(b model.Bid, auctionPublicID string) model.BidItem {
	return model.BidItem{
		ID:             strconv.FormatUint(b.ID, 10),
		AuctionID:      auctionPublicID,
		BidSeq:         b.BidSeq,
		BidderPublicID: b.BidderPublicID,
		BidderNickname: b.BidderNicknameSnapshot,
		Amount:         b.Amount,
		CreatedAt:      b.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
}

func dedupUint64(in []uint64) []uint64 {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[uint64]struct{}, len(in))
	out := make([]uint64, 0, len(in))
	for _, v := range in {
		if v == 0 {
			continue
		}
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	return out
}
