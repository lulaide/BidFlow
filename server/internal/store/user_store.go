package store

import (
	"context"
	"errors"
	"fmt"

	"bidflow/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserStore struct {
	db *gorm.DB
}

func NewUserStore(db *gorm.DB) *UserStore {
	return &UserStore{db: db}
}

func (s *UserStore) CreateUserWithWallet(ctx context.Context, user *model.User, initialBalanceFen int64) (*model.Wallet, error) {
	var wallet model.Wallet

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(user).Error; err != nil {
			if IsDuplicateEntry(err) {
				return model.ErrUsernameTaken
			}
			return fmt.Errorf("insert user: %w", err)
		}

		wallet = model.Wallet{
			UserID:           user.ID,
			AvailableBalance: initialBalanceFen,
			FrozenBalance:    0,
		}
		if err := tx.Create(&wallet).Error; err != nil {
			return fmt.Errorf("insert wallet: %w", err)
		}

		if initialBalanceFen > 0 {
			ledger := model.WalletLedger{
				UserID:         user.ID,
				EntryType:      model.LedgerEntryTopup,
				Amount:         initialBalanceFen,
				AvailableAfter: initialBalanceFen,
				FrozenAfter:    0,
				RefType:        "REGISTER_BONUS",
				RefID:          user.ID,
			}
			if err := tx.Create(&ledger).Error; err != nil {
				return fmt.Errorf("insert initial ledger: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &wallet, nil
}

func (s *UserStore) GetUserByUsername(ctx context.Context, username string) (*model.User, error) {
	var user model.User
	err := s.db.WithContext(ctx).Where("username = ?", username).First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, model.ErrNotFound
		}
		return nil, fmt.Errorf("query user by username: %w", err)
	}
	return &user, nil
}

func (s *UserStore) GetUserWithWallet(ctx context.Context, userID uint64) (*model.User, *model.Wallet, *model.MediaObject, error) {
	var user model.User
	if err := s.db.WithContext(ctx).First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil, model.ErrNotFound
		}
		return nil, nil, nil, fmt.Errorf("query user: %w", err)
	}

	var wallet model.Wallet
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).First(&wallet).Error; err != nil {
		return nil, nil, nil, fmt.Errorf("query wallet: %w", err)
	}

	var avatar *model.MediaObject
	if user.AvatarMediaID != nil {
		var m model.MediaObject
		if err := s.db.WithContext(ctx).First(&m, *user.AvatarMediaID).Error; err == nil {
			avatar = &m
		}
	}

	return &user, &wallet, avatar, nil
}

func (s *UserStore) UpdateProfile(ctx context.Context, userID uint64, nickname *string, avatarMediaID *uint64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return model.ErrNotFound
			}
			return fmt.Errorf("lock user: %w", err)
		}

		updates := map[string]any{}
		if nickname != nil {
			updates["nickname"] = *nickname
		}

		if avatarMediaID != nil {
			var media model.MediaObject
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&media, *avatarMediaID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return model.ErrMediaNotOwned
				}
				return fmt.Errorf("lock media object: %w", err)
			}
			if media.OwnerUserID != userID || media.Purpose != model.MediaPurposeAvatar {
				return model.ErrMediaNotOwned
			}
			if media.Status != model.MediaStatusAttached {
				if err := tx.Model(&media).Update("status", model.MediaStatusAttached).Error; err != nil {
					return fmt.Errorf("attach avatar media: %w", err)
				}
			}
			updates["avatar_media_id"] = *avatarMediaID
		}

		if len(updates) == 0 {
			return nil
		}
		if err := tx.Model(&user).Updates(updates).Error; err != nil {
			return fmt.Errorf("update user profile: %w", err)
		}
		return nil
	})
}

func (s *UserStore) CreateMediaObject(ctx context.Context, obj *model.MediaObject) error {
	if err := s.db.WithContext(ctx).Create(obj).Error; err != nil {
		return fmt.Errorf("insert media object: %w", err)
	}
	return nil
}

func (s *UserStore) GetMediaByID(ctx context.Context, mediaID uint64) (*model.MediaObject, error) {
	var obj model.MediaObject
	if err := s.db.WithContext(ctx).First(&obj, mediaID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, model.ErrNotFound
		}
		return nil, fmt.Errorf("query media object: %w", err)
	}
	return &obj, nil
}
