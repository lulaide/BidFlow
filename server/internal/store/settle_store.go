package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"bidflow/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SettleStore struct {
	db *gorm.DB
}

func NewSettleStore(db *gorm.DB) *SettleStore {
	return &SettleStore{db: db}
}

// FindDueAuctionIDs 利用 (status, end_at) 联合索引捞取到期尚未结拍的场次 ID。
func (s *SettleStore) FindDueAuctionIDs(ctx context.Context, limit int) ([]uint64, error) {
	if limit <= 0 {
		limit = 50
	}
	now, err := UTCNow(ctx, s.db)
	if err != nil {
		return nil, err
	}

	var ids []uint64
	if err := s.db.WithContext(ctx).
		Model(&model.Auction{}).
		Where("status = ? AND end_at <= ?", model.AuctionStatusOpen, now).
		Order("end_at ASC, id ASC").
		Limit(limit).
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("find due auctions: %w", err)
	}
	return ids, nil
}

// SettleAuction 在单个事务内完成到期结拍，严格复用与 PlaceBid 相同的全局加锁顺序防死锁：
// 先锁 auctions 行 -> 确认到期且仍为 OPEN -> 按 user_id 升序锁买家与卖家钱包 -> 核销冻结/入账/唯一成单/写事件。
// 重复调度同一场次会安全幂等返回 Settled=false。
func (s *SettleStore) SettleAuction(ctx context.Context, auctionID uint64) (*model.SettleResult, error) {
	res := &model.SettleResult{AuctionID: auctionID}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. 锁定目标场次行，串行化与最后一毫秒并发出价/重复结算的竞争。
		var auction model.Auction
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&auction, auctionID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return fmt.Errorf("lock auction for settle: %w", err)
		}

		// 2. 在锁内读取数据库权威 UTC 时间；若已结拍或因防狙击刚被顺延至未来，则幂等返回。
		now, err := UTCNow(ctx, tx)
		if err != nil {
			return err
		}
		if auction.Status != model.AuctionStatusOpen || now.Before(auction.EndAt) {
			return nil
		}

		nextVersion := auction.Version + 1

		// 3A. 无人出价：置为 UNSOLD 流拍，写入 AUCTION_UNSOLD 事件。
		if auction.BidCount == 0 || auction.LeaderID == nil {
			if err := tx.Model(&auction).Updates(map[string]any{
				"status":  model.AuctionStatusUnsold,
				"version": nextVersion,
			}).Error; err != nil {
				return fmt.Errorf("mark auction unsold: %w", err)
			}

			payload := model.AuctionUnsoldEventPayload{
				AuctionID: strconv.FormatUint(auction.ID, 10),
				Seq:       nextVersion,
				Version:   nextVersion,
				Status:    model.AuctionStatusUnsold,
				SettledAt: now.UTC().Format(time.RFC3339Nano),
			}
			rawPayload, err := json.Marshal(payload)
			if err != nil {
				return fmt.Errorf("marshal unsold payload: %w", err)
			}

			ev := model.AuctionEvent{
				AuctionID: auction.ID,
				Seq:       nextVersion,
				EventType: model.EventAuctionUnsold,
				Payload:   rawPayload,
			}
			if err := tx.Create(&ev).Error; err != nil {
				return fmt.Errorf("insert unsold event: %w", err)
			}

			res.Settled = true
			res.Outcome = model.AuctionStatusUnsold
			res.Event = &ev
			return nil
		}

		// 3B. 有人出价：查中标出价记录与买家信息。
		buyerID := *auction.LeaderID
		sellerID := auction.SellerID

		var winningBid model.Bid
		if err := tx.Where("auction_id = ? AND bid_seq = ?", auction.ID, auction.BidCount).
			First(&winningBid).Error; err != nil {
			return fmt.Errorf("load winning bid: %w", err)
		}

		// 4. 按 user_id 严格升序加行锁锁定买家和卖家钱包，彻底消除死锁。
		walletIDs := []uint64{buyerID, sellerID}
		slices.Sort(walletIDs)

		var lockedWallets []model.Wallet
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id IN ?", walletIDs).
			Order("user_id ASC").
			Find(&lockedWallets).Error; err != nil {
			return fmt.Errorf("lock buyer and seller wallets: %w", err)
		}
		walletsByUser := make(map[uint64]*model.Wallet, len(lockedWallets))
		for i := range lockedWallets {
			w := &lockedWallets[i]
			walletsByUser[w.UserID] = w
		}

		buyerWallet, okBuyer := walletsByUser[buyerID]
		sellerWallet, okSeller := walletsByUser[sellerID]
		if !okBuyer || !okSeller {
			return fmt.Errorf("missing wallet for settlement (buyer=%d, seller=%d)", buyerID, sellerID)
		}

		// 5. 锁定并核销买家的唯一 ACTIVE 冻结记录。
		var activeHold model.WalletHold
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("auction_id = ? AND status = ?", auction.ID, model.HoldStatusActive).
			First(&activeHold).Error; err != nil {
			return fmt.Errorf("lock active hold for settlement: %w", err)
		}
		if activeHold.UserID != buyerID || activeHold.Amount != auction.CurrentPrice {
			return fmt.Errorf("active hold mismatch on auction %d: hold(user=%d,amt=%d) != auction(leader=%d,price=%d)",
				auction.ID, activeHold.UserID, activeHold.Amount, buyerID, auction.CurrentPrice)
		}

		finalPrice := auction.CurrentPrice
		if err := tx.Model(&activeHold).Update("status", model.HoldStatusCaptured).Error; err != nil {
			return fmt.Errorf("mark hold captured: %w", err)
		}

		// 买家扣减冻结余额，卖家增加可用余额。
		buyerWallet.FrozenBalance -= finalPrice
		if err := tx.Model(buyerWallet).Update("frozen_balance", buyerWallet.FrozenBalance).Error; err != nil {
			return fmt.Errorf("deduct buyer frozen balance: %w", err)
		}
		sellerWallet.AvailableBalance += finalPrice
		if err := tx.Model(sellerWallet).Update("available_balance", sellerWallet.AvailableBalance).Error; err != nil {
			return fmt.Errorf("credit seller available balance: %w", err)
		}

		// 6. 插入唯一成交单（orders.uq_orders_auction 兜底防重）。
		order := model.Order{
			AuctionID:    auction.ID,
			BuyerID:      buyerID,
			SellerID:     sellerID,
			FinalPrice:   finalPrice,
			WinningBidID: winningBid.ID,
			CreatedAt:    now,
		}
		if err := tx.Create(&order).Error; err != nil {
			return fmt.Errorf("insert unique order: %w", err)
		}

		// 7. 写入买卖双方可审计资金流水。
		ledgers := []model.WalletLedger{
			{
				UserID:         buyerID,
				EntryType:      model.LedgerEntryCapture,
				Amount:         finalPrice,
				AvailableAfter: buyerWallet.AvailableBalance,
				FrozenAfter:    buyerWallet.FrozenBalance,
				RefType:        "ORDER",
				RefID:          order.ID,
			},
			{
				UserID:         sellerID,
				EntryType:      model.LedgerEntryCredit,
				Amount:         finalPrice,
				AvailableAfter: sellerWallet.AvailableBalance,
				FrozenAfter:    sellerWallet.FrozenBalance,
				RefType:        "ORDER",
				RefID:          order.ID,
			},
		}
		if err := tx.Create(&ledgers).Error; err != nil {
			return fmt.Errorf("insert settlement ledgers: %w", err)
		}

		// 8. 置场次为 SOLD 并写入 AUCTION_SOLD 事件。
		if err := tx.Model(&auction).Updates(map[string]any{
			"status":  model.AuctionStatusSold,
			"version": nextVersion,
		}).Error; err != nil {
			return fmt.Errorf("mark auction sold: %w", err)
		}

		payload := model.AuctionSoldEventPayload{
			AuctionID:      strconv.FormatUint(auction.ID, 10),
			Seq:            nextVersion,
			Version:        nextVersion,
			Status:         model.AuctionStatusSold,
			OrderID:        strconv.FormatUint(order.ID, 10),
			FinalPrice:     finalPrice,
			WinnerPublicID: winningBid.BidderPublicID,
			WinnerNickname: winningBid.BidderNicknameSnapshot,
			SettledAt:      now.UTC().Format(time.RFC3339Nano),
		}
		rawPayload, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal sold payload: %w", err)
		}

		ev := model.AuctionEvent{
			AuctionID: auction.ID,
			Seq:       nextVersion,
			EventType: model.EventAuctionSold,
			Payload:   rawPayload,
		}
		if err := tx.Create(&ev).Error; err != nil {
			return fmt.Errorf("insert sold event: %w", err)
		}

		res.Settled = true
		res.Outcome = model.AuctionStatusSold
		res.Order = &order
		res.Event = &ev
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
