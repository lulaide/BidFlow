package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"bidflow/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type WalletStore struct {
	db *gorm.DB
}

func NewWalletStore(db *gorm.DB) *WalletStore {
	return &WalletStore{db: db}
}

func (s *WalletStore) GetOverview(ctx context.Context, userID uint64, ledgerLimit int) (*model.WalletOverview, error) {
	if ledgerLimit <= 0 {
		ledgerLimit = 50
	}

	var wallet model.Wallet
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).First(&wallet).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, model.ErrNotFound
		}
		return nil, fmt.Errorf("query wallet: %w", err)
	}

	var holds []model.WalletHold
	if err := s.db.WithContext(ctx).
		Where("user_id = ? AND status = ?", userID, model.HoldStatusActive).
		Order("updated_at DESC").
		Find(&holds).Error; err != nil {
		return nil, fmt.Errorf("query active holds: %w", err)
	}

	type auctionMeta struct {
		PublicID string
		Title    string
	}
	auctionMetas := make(map[uint64]auctionMeta, len(holds))
	if len(holds) > 0 {
		auctionIDs := make([]uint64, 0, len(holds))
		for _, h := range holds {
			auctionIDs = append(auctionIDs, h.AuctionID)
		}
		var auctions []model.Auction
		if err := s.db.WithContext(ctx).Select("id", "public_id", "title").Where("id IN ?", auctionIDs).Find(&auctions).Error; err != nil {
			return nil, fmt.Errorf("query hold auction titles: %w", err)
		}
		for _, a := range auctions {
			auctionMetas[a.ID] = auctionMeta{PublicID: a.PublicID, Title: a.Title}
		}
	}

	holdItems := make([]model.WalletHoldItem, 0, len(holds))
	for _, h := range holds {
		meta := auctionMetas[h.AuctionID]
		holdItems = append(holdItems, model.WalletHoldItem{
			ID:           strconv.FormatUint(h.ID, 10),
			AuctionID:    meta.PublicID,
			AuctionTitle: meta.Title,
			Amount:       h.Amount,
			Status:       h.Status,
			UpdatedAt:    h.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}

	var ledgers []model.WalletLedger
	if err := s.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("id DESC").
		Limit(ledgerLimit).
		Find(&ledgers).Error; err != nil {
		return nil, fmt.Errorf("query wallet ledger: %w", err)
	}

	ledgerItems := make([]model.WalletLedgerItem, 0, len(ledgers))
	for _, l := range ledgers {
		ledgerItems = append(ledgerItems, model.WalletLedgerItem{
			ID:             strconv.FormatUint(l.ID, 10),
			EntryType:      l.EntryType,
			Amount:         l.Amount,
			AvailableAfter: l.AvailableAfter,
			FrozenAfter:    l.FrozenAfter,
			RefType:        l.RefType,
			RefID:          strconv.FormatUint(l.RefID, 10),
			CreatedAt:      l.CreatedAt.UTC().Format(time.RFC3339),
		})
	}

	return &model.WalletOverview{
		AvailableBalance: wallet.AvailableBalance,
		FrozenBalance:    wallet.FrozenBalance,
		ActiveHolds:      holdItems,
		RecentLedger:     ledgerItems,
	}, nil
}

func (s *WalletStore) TopUp(ctx context.Context, userID uint64, amount int64) (*model.Wallet, error) {
	var wallet model.Wallet
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ?", userID).
			First(&wallet).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return model.ErrNotFound
			}
			return fmt.Errorf("lock wallet for topup: %w", err)
		}

		wallet.AvailableBalance += amount
		if err := tx.Model(&wallet).Update("available_balance", wallet.AvailableBalance).Error; err != nil {
			return fmt.Errorf("update wallet topup: %w", err)
		}

		if err := tx.Create(&model.WalletLedger{
			UserID:         userID,
			EntryType:      model.LedgerEntryTopup,
			Amount:         amount,
			AvailableAfter: wallet.AvailableBalance,
			FrozenAfter:    wallet.FrozenBalance,
			RefType:        "DEMO_TOPUP",
			RefID:          userID,
		}).Error; err != nil {
			return fmt.Errorf("insert topup ledger: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &wallet, nil
}
