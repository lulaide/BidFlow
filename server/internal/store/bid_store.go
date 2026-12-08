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

const (
	AntiSnipeWindow = 30 * time.Second
	AntiSnipeExtend = 30 * time.Second
)

type BidStore struct {
	db *gorm.DB
}

func NewBidStore(db *gorm.DB) *BidStore {
	return &BidStore{db: db}
}

type PlaceBidTxInput struct {
	AuctionID uint64
	BidderID  uint64
	Amount    int64
	RequestID string
}

// PlaceBid 执行强一致、防死锁的核心出价事务。
// 全局加锁不变式：单事务最多锁 1 条 auctions 行，且必须先锁 auctions，再按 user_id 升序锁 wallets。
func (s *BidStore) PlaceBid(ctx context.Context, in PlaceBidTxInput) (*model.PlaceBidResult, error) {
	var result *model.PlaceBidResult

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. 先加行锁锁定目标场次，串行化同一场拍卖的所有并发写操作。
		var auction model.Auction
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&auction, in.AuctionID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return model.ErrNotFound
			}
			return fmt.Errorf("lock auction: %w", err)
		}

		// 2. 幂等校验：在锁钱包之前先按 (auction_id, bidder_id, request_id) 查已确认出价。
		// 同键同金额直接返回原结果；同键不同金额返回冲突（409）。
		var existingBid model.Bid
		err := tx.Where("auction_id = ? AND bidder_id = ? AND request_id = ?",
			in.AuctionID, in.BidderID, in.RequestID).First(&existingBid).Error
		if err == nil {
			if existingBid.Amount != in.Amount {
				return model.ErrIdempotencyConflict
			}
			result = &model.PlaceBidResult{
				Bid:          toBidItem(existingBid),
				AuctionID:    strconv.FormatUint(auction.ID, 10),
				CurrentPrice: auction.CurrentPrice,
				NextMinBid:   auction.NextMinBid(),
				BidCount:     auction.BidCount,
				Version:      auction.Version,
				EndAt:        auction.EndAt.UTC().Format(time.RFC3339Nano),
				Idempotent:   true,
			}
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("check idempotent bid: %w", err)
		}

		// 3. 在锁钱包前先用数据库权威 UTC 时间完成廉价校验，无效请求尽早回滚，避免无谓争抢钱包锁。
		now, err := UTCNow(ctx, tx)
		if err != nil {
			return err
		}
		if auction.Status != model.AuctionStatusOpen {
			return model.ErrAuctionNotOpen
		}
		if now.Before(auction.StartsAt) {
			return model.ErrAuctionNotStarted
		}
		if !now.Before(auction.EndAt) {
			return model.ErrAuctionEnded
		}
		if auction.SellerID == in.BidderID {
			return model.ErrSelfBidForbidden
		}
		if in.Amount < auction.NextMinBid() {
			return fmt.Errorf("%w: minimum next bid is %d", model.ErrBidTooLow, auction.NextMinBid())
		}

		var bidder model.User
		if err := tx.First(&bidder, in.BidderID).Error; err != nil {
			return fmt.Errorf("load bidder: %w", err)
		}

		// 4. 按 user_id 严格升序加行锁锁定涉及的钱包，从根源消除跨场次并发出价与结拍之间的死锁。
		walletIDs := []uint64{in.BidderID}
		if auction.LeaderID != nil && *auction.LeaderID != in.BidderID {
			walletIDs = append(walletIDs, *auction.LeaderID)
		}
		slices.Sort(walletIDs)

		var lockedWallets []model.Wallet
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id IN ?", walletIDs).
			Order("user_id ASC").
			Find(&lockedWallets).Error; err != nil {
			return fmt.Errorf("lock wallets: %w", err)
		}
		walletsByUser := make(map[uint64]*model.Wallet, len(lockedWallets))
		for i := range lockedWallets {
			w := &lockedWallets[i]
			walletsByUser[w.UserID] = w
		}

		bidderWallet, ok := walletsByUser[in.BidderID]
		if !ok {
			return fmt.Errorf("wallet not found for bidder %d", in.BidderID)
		}

		sameLeader := auction.LeaderID != nil && *auction.LeaderID == in.BidderID

		// 写任何记录前先校验余额是否足够（同一领先者自加价只需补差额，换人领先需冻结全额）。
		requiredFreeze := in.Amount
		if sameLeader {
			requiredFreeze = in.Amount - auction.CurrentPrice
		}
		if bidderWallet.AvailableBalance < requiredFreeze {
			return model.ErrInsufficientFund
		}

		// 5. 先落库已确认出价记录，以便下方 wallet_ledger 流水直接关联 bid.ID。
		nextBidSeq := auction.BidCount + 1
		nextVersion := auction.Version + 1

		bid := model.Bid{
			AuctionID:              auction.ID,
			BidSeq:                 nextBidSeq,
			BidderID:               in.BidderID,
			BidderPublicID:         bidder.PublicID,
			BidderNicknameSnapshot: bidder.Nickname,
			Amount:                 in.Amount,
			RequestID:              in.RequestID,
			CreatedAt:              now,
		}
		if err := tx.Create(&bid).Error; err != nil {
			return fmt.Errorf("insert bid: %w", err)
		}

		// 6. 执行资金冻结/补差额/解冻，并写入可对账的 wallet_ledger 流水。
		if sameLeader {
			var activeHold model.WalletHold
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("auction_id = ? AND status = ?", auction.ID, model.HoldStatusActive).
				First(&activeHold).Error; err != nil {
				return fmt.Errorf("lock existing leader hold: %w", err)
			}

			bidderWallet.AvailableBalance -= requiredFreeze
			bidderWallet.FrozenBalance += requiredFreeze
			if err := tx.Model(bidderWallet).Updates(map[string]any{
				"available_balance": bidderWallet.AvailableBalance,
				"frozen_balance":    bidderWallet.FrozenBalance,
			}).Error; err != nil {
				return fmt.Errorf("update leader wallet diff: %w", err)
			}

			if err := tx.Model(&activeHold).Update("amount", in.Amount).Error; err != nil {
				return fmt.Errorf("update leader hold amount: %w", err)
			}

			if err := tx.Create(&model.WalletLedger{
				UserID:         in.BidderID,
				EntryType:      model.LedgerEntryFreeze,
				Amount:         requiredFreeze,
				AvailableAfter: bidderWallet.AvailableBalance,
				FrozenAfter:    bidderWallet.FrozenBalance,
				RefType:        "BID",
				RefID:          bid.ID,
			}).Error; err != nil {
				return fmt.Errorf("insert leader diff freeze ledger: %w", err)
			}
		} else {
			// 换人领先：必须先将原领先者的冻结标为 RELEASED，再插入新 ACTIVE 记录，
			// 否则会触发 MySQL 8 生成列唯一约束 uq_wallet_holds_one_active_per_auction。
			if auction.LeaderID != nil {
				prevLeaderID := *auction.LeaderID
				prevWallet, ok := walletsByUser[prevLeaderID]
				if !ok {
					return fmt.Errorf("wallet not found for previous leader %d", prevLeaderID)
				}

				var prevHold model.WalletHold
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("auction_id = ? AND status = ?", auction.ID, model.HoldStatusActive).
					First(&prevHold).Error; err != nil {
					return fmt.Errorf("lock previous leader hold: %w", err)
				}

				if err := tx.Model(&prevHold).Update("status", model.HoldStatusReleased).Error; err != nil {
					return fmt.Errorf("release previous leader hold: %w", err)
				}

				prevWallet.FrozenBalance -= prevHold.Amount
				prevWallet.AvailableBalance += prevHold.Amount
				if err := tx.Model(prevWallet).Updates(map[string]any{
					"available_balance": prevWallet.AvailableBalance,
					"frozen_balance":    prevWallet.FrozenBalance,
				}).Error; err != nil {
					return fmt.Errorf("refund previous leader wallet: %w", err)
				}

				if err := tx.Create(&model.WalletLedger{
					UserID:         prevLeaderID,
					EntryType:      model.LedgerEntryUnfreeze,
					Amount:         prevHold.Amount,
					AvailableAfter: prevWallet.AvailableBalance,
					FrozenAfter:    prevWallet.FrozenBalance,
					RefType:        "BID",
					RefID:          bid.ID,
				}).Error; err != nil {
					return fmt.Errorf("insert unfreeze ledger: %w", err)
				}
			}

			// 冻结新领先者的全额出价，并记录冻结明细与流水。
			bidderWallet.AvailableBalance -= in.Amount
			bidderWallet.FrozenBalance += in.Amount
			if err := tx.Model(bidderWallet).Updates(map[string]any{
				"available_balance": bidderWallet.AvailableBalance,
				"frozen_balance":    bidderWallet.FrozenBalance,
			}).Error; err != nil {
				return fmt.Errorf("freeze bidder wallet: %w", err)
			}

			if err := tx.Create(&model.WalletHold{
				AuctionID: auction.ID,
				UserID:    in.BidderID,
				Amount:    in.Amount,
				Status:    model.HoldStatusActive,
			}).Error; err != nil {
				return fmt.Errorf("insert active hold: %w", err)
			}

			if err := tx.Create(&model.WalletLedger{
				UserID:         in.BidderID,
				EntryType:      model.LedgerEntryFreeze,
				Amount:         in.Amount,
				AvailableAfter: bidderWallet.AvailableBalance,
				FrozenAfter:    bidderWallet.FrozenBalance,
				RefType:        "BID",
				RefID:          bid.ID,
			}).Error; err != nil {
				return fmt.Errorf("insert freeze ledger: %w", err)
			}
		}

		// 7. 防狙击延时（Soft-Close）：距离结拍不足 30 秒产生有效出价时自动顺延 30 秒，不超过 max_end_at 上限。
		extended := false
		newEndAt := auction.EndAt
		if auction.EndAt.Sub(now) <= AntiSnipeWindow && auction.EndAt.Before(auction.MaxEndAt) {
			candidate := now.Add(AntiSnipeExtend)
			if candidate.After(auction.MaxEndAt) {
				candidate = auction.MaxEndAt
			}
			if candidate.After(auction.EndAt) {
				newEndAt = candidate
				extended = true
			}
		}

		// 8. 更新场次状态并追加统一事件 auction_events（同时作为 Outbox 与 SSE 断点重放日志）。
		leaderID := in.BidderID
		auction.CurrentPrice = in.Amount
		auction.LeaderID = &leaderID
		auction.BidCount = nextBidSeq
		auction.Version = nextVersion
		auction.EndAt = newEndAt

		if err := tx.Model(&auction).Updates(map[string]any{
			"current_price": auction.CurrentPrice,
			"leader_id":     leaderID,
			"bid_count":     auction.BidCount,
			"version":       auction.Version,
			"end_at":        auction.EndAt,
		}).Error; err != nil {
			return fmt.Errorf("update auction state: %w", err)
		}

		bidItem := toBidItem(bid)
		eventPayload := model.BidPlacedEventPayload{
			AuctionID:    strconv.FormatUint(auction.ID, 10),
			Seq:          auction.Version,
			Version:      auction.Version,
			Bid:          bidItem,
			CurrentPrice: auction.CurrentPrice,
			NextMinBid:   auction.NextMinBid(),
			BidCount:     auction.BidCount,
			EndAt:        auction.EndAt.UTC().Format(time.RFC3339Nano),
			Extended:     extended,
		}
		rawPayload, err := json.Marshal(eventPayload)
		if err != nil {
			return fmt.Errorf("marshal bid event payload: %w", err)
		}

		event := model.AuctionEvent{
			AuctionID: auction.ID,
			Seq:       auction.Version,
			EventType: model.EventBidPlaced,
			Payload:   rawPayload,
		}
		if err := tx.Create(&event).Error; err != nil {
			return fmt.Errorf("insert auction event: %w", err)
		}

		result = &model.PlaceBidResult{
			Bid:          bidItem,
			AuctionID:    strconv.FormatUint(auction.ID, 10),
			CurrentPrice: auction.CurrentPrice,
			NextMinBid:   auction.NextMinBid(),
			BidCount:     auction.BidCount,
			Version:      auction.Version,
			EndAt:        auction.EndAt.UTC().Format(time.RFC3339Nano),
			Extended:     extended,
			Idempotent:   false,
			Event:        &event,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
