package model

import "time"

type MediaPurpose string

const (
	MediaPurposeAuctionImage MediaPurpose = "AUCTION_IMAGE"
	MediaPurposeAvatar       MediaPurpose = "AVATAR"
)

type MediaStatus string

const (
	MediaStatusPending  MediaStatus = "PENDING"
	MediaStatusAttached MediaStatus = "ATTACHED"
)

type LedgerEntryType string

const (
	LedgerEntryTopup    LedgerEntryType = "TOPUP"
	LedgerEntryFreeze   LedgerEntryType = "FREEZE"
	LedgerEntryUnfreeze LedgerEntryType = "UNFREEZE"
	LedgerEntryCapture  LedgerEntryType = "CAPTURE"
	LedgerEntryCredit   LedgerEntryType = "CREDIT"
)

type User struct {
	ID            uint64    `gorm:"primaryKey;autoIncrement"`
	PublicID      string    `gorm:"column:public_id;type:char(26);not null;uniqueIndex"`
	Username      string    `gorm:"column:username;type:varchar(64);not null;uniqueIndex"`
	Nickname      string    `gorm:"column:nickname;type:varchar(64);not null"`
	PasswordHash  string    `gorm:"column:password_hash;type:varchar(255);not null"`
	AvatarMediaID *uint64   `gorm:"column:avatar_media_id"`
	CreatedAt     time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt     time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (User) TableName() string { return "users" }

type Wallet struct {
	UserID           uint64    `gorm:"column:user_id;primaryKey"`
	AvailableBalance int64     `gorm:"column:available_balance;not null"`
	FrozenBalance    int64     `gorm:"column:frozen_balance;not null"`
	UpdatedAt        time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (Wallet) TableName() string { return "wallets" }

type WalletLedger struct {
	ID             uint64          `gorm:"primaryKey;autoIncrement"`
	UserID         uint64          `gorm:"column:user_id;not null"`
	EntryType      LedgerEntryType `gorm:"column:entry_type;not null"`
	Amount         int64           `gorm:"column:amount;not null"`
	AvailableAfter int64           `gorm:"column:available_after;not null"`
	FrozenAfter    int64           `gorm:"column:frozen_after;not null"`
	RefType        string          `gorm:"column:ref_type;not null"`
	RefID          uint64          `gorm:"column:ref_id;not null"`
	CreatedAt      time.Time       `gorm:"column:created_at;autoCreateTime"`
}

func (WalletLedger) TableName() string { return "wallet_ledger" }

type MediaObject struct {
	ID          uint64       `gorm:"primaryKey;autoIncrement"`
	ObjectKey   string       `gorm:"column:object_key;type:varchar(255);not null;uniqueIndex"`
	OwnerUserID uint64       `gorm:"column:owner_user_id;not null"`
	Purpose     MediaPurpose `gorm:"column:purpose;not null"`
	ContentType string       `gorm:"column:content_type;not null"`
	SizeBytes   uint64       `gorm:"column:size_bytes;not null"`
	Status      MediaStatus  `gorm:"column:status;not null"`
	CreatedAt   time.Time    `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt   time.Time    `gorm:"column:updated_at;autoUpdateTime"`
}

func (MediaObject) TableName() string { return "media_objects" }

// UserProfile is the safe authenticated user response DTO (never exposes password hash).
type UserProfile struct {
	ID               string  `json:"id"`
	PublicID         string  `json:"public_id"`
	Username         string  `json:"username"`
	Nickname         string  `json:"nickname"`
	AvatarMediaID    *string `json:"avatar_media_id"`
	AvatarURL        *string `json:"avatar_url"`
	AvailableBalance int64   `json:"available_balance"`
	FrozenBalance    int64   `json:"frozen_balance"`
	CreatedAt        string  `json:"created_at"`
}

// MediaUploadResult is returned after uploading a validated image to object storage.
type MediaUploadResult struct {
	ID          string       `json:"id"`
	ObjectKey   string       `json:"object_key"`
	URL         string       `json:"url"`
	Purpose     MediaPurpose `json:"purpose"`
	ContentType string       `json:"content_type"`
	SizeBytes   uint64       `json:"size_bytes"`
}
