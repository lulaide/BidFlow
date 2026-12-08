package service

import (
	"context"
	"fmt"

	"bidflow/internal/model"
	"bidflow/internal/store"
)

const (
	minDemoTopUpFen int64 = 100         // ¥1.00
	maxDemoTopUpFen int64 = 100_000_000 // ¥1,000,000.00
)

type WalletService struct {
	wallets *store.WalletStore
}

func NewWalletService(wallets *store.WalletStore) *WalletService {
	return &WalletService{wallets: wallets}
}

func (s *WalletService) GetOverview(ctx context.Context, userID uint64) (*model.WalletOverview, error) {
	return s.wallets.GetOverview(ctx, userID, 50)
}

func (s *WalletService) TopUp(ctx context.Context, userID uint64, amountFen int64) (*model.WalletOverview, error) {
	if amountFen < minDemoTopUpFen || amountFen > maxDemoTopUpFen {
		return nil, fmt.Errorf("%w: top-up amount must be between %d and %d fen", model.ErrInvalidInput, minDemoTopUpFen, maxDemoTopUpFen)
	}
	if _, err := s.wallets.TopUp(ctx, userID, amountFen); err != nil {
		return nil, err
	}
	return s.wallets.GetOverview(ctx, userID, 50)
}
