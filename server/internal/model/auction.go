package model

import (
	"encoding/json"
	"time"
)

type AuctionStatus string

const (
	AuctionStatusOpen   AuctionStatus = "OPEN"
	AuctionStatusSold   AuctionStatus = "SOLD"
	AuctionStatusUnsold AuctionStatus = "UNSOLD"
)

type DisplayStatus string

const (
	DisplayStatusUpcoming DisplayStatus = "UPCOMING"
	DisplayStatusLive     DisplayStatus = "LIVE"
	DisplayStatusSettling DisplayStatus = "SETTLING"
	DisplayStatusSold     DisplayStatus = "SOLD"
	DisplayStatusUnsold   DisplayStatus = "UNSOLD"
)

type HoldStatus string

const (
	HoldStatusActive   HoldStatus = "ACTIVE"
	HoldStatusReleased HoldStatus = "RELEASED"
	HoldStatusCaptured HoldStatus = "CAPTURED"
)

type AuctionEventType string

const (
	EventBidPlaced     AuctionEventType = "BID_PLACED"
	EventAuctionSold   AuctionEventType = "AUCTION_SOLD"
	EventAuctionUnsold AuctionEventType = "AUCTION_UNSOLD"
)

type Auction struct {
	ID           uint64        `gorm:"primaryKey;autoIncrement"`
	PublicID     string        `gorm:"column:public_id;type:char(26);not null;uniqueIndex"`
	SellerID     uint64        `gorm:"column:seller_id;not null"`
	Title        string        `gorm:"column:title;not null"`
	Description  string        `gorm:"column:description;not null"`
	CoverMediaID *uint64       `gorm:"column:cover_media_id"`
	StartPrice   int64         `gorm:"column:start_price;not null"`
	MinIncrement int64         `gorm:"column:min_increment;not null"`
	CurrentPrice int64         `gorm:"column:current_price;not null"`
	LeaderID     *uint64       `gorm:"column:leader_id"`
	BidCount     uint64        `gorm:"column:bid_count;not null"`
	Version      uint64        `gorm:"column:version;not null"`
	Status       AuctionStatus `gorm:"column:status;not null"`
	StartsAt     time.Time     `gorm:"column:starts_at;not null"`
	EndAt        time.Time     `gorm:"column:end_at;not null"`
	MaxEndAt     time.Time     `gorm:"column:max_end_at;not null"`
	CreatedAt    time.Time     `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt    time.Time     `gorm:"column:updated_at;autoUpdateTime"`
}

func (Auction) TableName() string { return "auctions" }

// DeriveDisplayStatus 根据持久化状态与服务端 UTC 时间派生前端展示状态（定时开拍零延迟放行）。
func DeriveDisplayStatus(status AuctionStatus, startsAt, endAt, now time.Time) DisplayStatus {
	switch status {
	case AuctionStatusSold:
		return DisplayStatusSold
	case AuctionStatusUnsold:
		return DisplayStatusUnsold
	default:
		if now.Before(startsAt) {
			return DisplayStatusUpcoming
		}
		if !now.Before(endAt) {
			return DisplayStatusSettling
		}
		return DisplayStatusLive
	}
}

// NextMinBid 计算下一笔合法出价的最低金额（单位：分）。
func (a *Auction) NextMinBid() int64 {
	if a.BidCount == 0 {
		return a.StartPrice
	}
	return a.CurrentPrice + a.MinIncrement
}

type WalletHold struct {
	ID        uint64     `gorm:"primaryKey;autoIncrement"`
	AuctionID uint64     `gorm:"column:auction_id;not null"`
	UserID    uint64     `gorm:"column:user_id;not null"`
	Amount    int64      `gorm:"column:amount;not null"`
	Status    HoldStatus `gorm:"column:status;not null"`
	CreatedAt time.Time  `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

func (WalletHold) TableName() string { return "wallet_holds" }

type Bid struct {
	ID                     uint64    `gorm:"primaryKey;autoIncrement"`
	AuctionID              uint64    `gorm:"column:auction_id;not null"`
	BidSeq                 uint64    `gorm:"column:bid_seq;not null"`
	BidderID               uint64    `gorm:"column:bidder_id;not null"`
	BidderPublicID         string    `gorm:"column:bidder_public_id;not null"`
	BidderNicknameSnapshot string    `gorm:"column:bidder_nickname_snapshot;not null"`
	Amount                 int64     `gorm:"column:amount;not null"`
	RequestID              string    `gorm:"column:request_id;not null"`
	CreatedAt              time.Time `gorm:"column:created_at;autoCreateTime"`
}

func (Bid) TableName() string { return "bids" }

type Order struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement"`
	AuctionID    uint64    `gorm:"column:auction_id;not null;uniqueIndex"`
	BuyerID      uint64    `gorm:"column:buyer_id;not null"`
	SellerID     uint64    `gorm:"column:seller_id;not null"`
	FinalPrice   int64     `gorm:"column:final_price;not null"`
	WinningBidID uint64    `gorm:"column:winning_bid_id;not null"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime"`
}

func (Order) TableName() string { return "orders" }

type AuctionEvent struct {
	ID          uint64           `gorm:"primaryKey;autoIncrement"`
	AuctionID   uint64           `gorm:"column:auction_id;not null"`
	Seq         uint64           `gorm:"column:seq;not null"`
	EventType   AuctionEventType `gorm:"column:event_type;not null"`
	Payload     json.RawMessage  `gorm:"column:payload;type:json;not null"`
	PublishedAt *time.Time       `gorm:"column:published_at"`
	LeaseUntil  *time.Time       `gorm:"column:lease_until"`
	CreatedAt   time.Time        `gorm:"column:created_at;autoCreateTime"`
}

func (AuctionEvent) TableName() string { return "auction_events" }

// ---- Public & Authenticated API DTOs ----

type PublicUser struct {
	PublicID  string  `json:"public_id"`
	Nickname  string  `json:"nickname"`
	AvatarURL *string `json:"avatar_url"`
}

type AuctionSummary struct {
	InternalID    uint64        `json:"-"`
	ID            string        `json:"id"`
	Title         string        `json:"title"`
	Description   string        `json:"description"`
	CoverURL      *string       `json:"cover_url"`
	Seller        PublicUser    `json:"seller"`
	StartPrice    int64         `json:"start_price"`
	MinIncrement  int64         `json:"min_increment"`
	CurrentPrice  int64         `json:"current_price"`
	NextMinBid    int64         `json:"next_min_bid"`
	Leader        *PublicUser   `json:"leader"`
	BidCount      uint64        `json:"bid_count"`
	Version       uint64        `json:"version"`
	Status        AuctionStatus `json:"status"`
	DisplayStatus DisplayStatus `json:"display_status"`
	StartsAt      string        `json:"starts_at"`
	EndAt         string        `json:"end_at"`
	MaxEndAt      string        `json:"max_end_at"`
	CreatedAt     string        `json:"created_at"`
}

type BidItem struct {
	ID             string `json:"id"`
	AuctionID      string `json:"auction_id"`
	BidSeq         uint64 `json:"bid_seq"`
	BidderPublicID string `json:"bidder_public_id"`
	BidderNickname string `json:"bidder_nickname"`
	Amount         int64  `json:"amount"`
	CreatedAt      string `json:"created_at"`
}

type AuctionDetailSnapshot struct {
	Auction    AuctionSummary `json:"auction"`
	RecentBids []BidItem      `json:"recent_bids"`
	ServerNow  string         `json:"server_now"`
	CacheHit   bool           `json:"cache_hit,omitempty"`
}

type PriceCurvePoint struct {
	BidSeq         uint64 `json:"bid_seq"`
	Amount         int64  `json:"amount"`
	BidderPublicID string `json:"bidder_public_id"`
	BidderNickname string `json:"bidder_nickname"`
	CreatedAt      string `json:"created_at"`
}

type BidPlacedEventPayload struct {
	AuctionID    string  `json:"auction_id"`
	Seq          uint64  `json:"seq"`
	Version      uint64  `json:"version"`
	Bid          BidItem `json:"bid"`
	CurrentPrice int64   `json:"current_price"`
	NextMinBid   int64   `json:"next_min_bid"`
	BidCount     uint64  `json:"bid_count"`
	EndAt        string  `json:"end_at"`
	Extended     bool    `json:"extended"`
}

type AuctionSoldEventPayload struct {
	AuctionID      string        `json:"auction_id"`
	Seq            uint64        `json:"seq"`
	Version        uint64        `json:"version"`
	Status         AuctionStatus `json:"status"`
	OrderID        string        `json:"order_id"`
	FinalPrice     int64         `json:"final_price"`
	WinnerPublicID string        `json:"winner_public_id"`
	WinnerNickname string        `json:"winner_nickname"`
	SettledAt      string        `json:"settled_at"`
}

type AuctionUnsoldEventPayload struct {
	AuctionID string        `json:"auction_id"`
	Seq       uint64        `json:"seq"`
	Version   uint64        `json:"version"`
	Status    AuctionStatus `json:"status"`
	SettledAt string        `json:"settled_at"`
}

// PubSubEventMessage 是跨实例 Redis Pub/Sub 通道上传输的统一事件信封。
type PubSubEventMessage struct {
	AuctionID uint64           `json:"auction_id"`
	Seq       uint64           `json:"seq"`
	EventType AuctionEventType `json:"event_type"`
	Payload   json.RawMessage  `json:"payload"`
}

type SettleResult struct {
	AuctionID uint64
	Settled   bool
	Outcome   AuctionStatus // SOLD 或 UNSOLD（Settled=true 时有效）
	Order     *Order
	Event     *AuctionEvent
}

type PlaceBidResult struct {
	Bid          BidItem       `json:"bid"`
	AuctionID    string        `json:"auction_id"`
	CurrentPrice int64         `json:"current_price"`
	NextMinBid   int64         `json:"next_min_bid"`
	BidCount     uint64        `json:"bid_count"`
	Version      uint64        `json:"version"`
	EndAt        string        `json:"end_at"`
	Extended     bool          `json:"extended"`
	Idempotent   bool          `json:"idempotent"`
	Event        *AuctionEvent `json:"-"`
}

type WalletHoldItem struct {
	ID           string     `json:"id"`
	AuctionID    string     `json:"auction_id"`
	AuctionTitle string     `json:"auction_title"`
	Amount       int64      `json:"amount"`
	Status       HoldStatus `json:"status"`
	UpdatedAt    string     `json:"updated_at"`
}

type WalletLedgerItem struct {
	ID             string          `json:"id"`
	EntryType      LedgerEntryType `json:"entry_type"`
	Amount         int64           `json:"amount"`
	AvailableAfter int64           `json:"available_after"`
	FrozenAfter    int64           `json:"frozen_after"`
	RefType        string          `json:"ref_type"`
	RefID          string          `json:"ref_id"`
	CreatedAt      string          `json:"created_at"`
}

type WalletOverview struct {
	AvailableBalance int64              `json:"available_balance"`
	FrozenBalance    int64              `json:"frozen_balance"`
	ActiveHolds      []WalletHoldItem   `json:"active_holds"`
	RecentLedger     []WalletLedgerItem `json:"recent_ledger"`
}

type MyBidItem struct {
	ID            string        `json:"id"`
	AuctionID     string        `json:"auction_id"`
	AuctionTitle  string        `json:"auction_title"`
	BidSeq        uint64        `json:"bid_seq"`
	Amount        int64         `json:"amount"`
	CurrentPrice  int64         `json:"current_price"`
	IsLeading     bool          `json:"is_leading"`
	AuctionStatus AuctionStatus `json:"auction_status"`
	DisplayStatus DisplayStatus `json:"display_status"`
	CreatedAt     string        `json:"created_at"`
}

type OrderItem struct {
	ID           string     `json:"id"`
	AuctionID    string     `json:"auction_id"`
	AuctionTitle string     `json:"auction_title"`
	CoverURL     *string    `json:"cover_url"`
	Role         string     `json:"role"` // "BUYER" or "SELLER"
	Counterparty PublicUser `json:"counterparty"`
	FinalPrice   int64      `json:"final_price"`
	WinningBidID string     `json:"winning_bid_id"`
	CreatedAt    string     `json:"created_at"`
}
