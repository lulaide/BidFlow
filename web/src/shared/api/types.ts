export type MediaPurpose = 'AUCTION_IMAGE' | 'AVATAR';
export type AuctionStatus = 'OPEN' | 'SOLD' | 'UNSOLD';
export type DisplayStatus = 'UPCOMING' | 'LIVE' | 'SETTLING' | 'SOLD' | 'UNSOLD';
export type HoldStatus = 'ACTIVE' | 'RELEASED' | 'CAPTURED';
export type LedgerEntryType = 'TOPUP' | 'FREEZE' | 'UNFREEZE' | 'CAPTURE' | 'CREDIT';

export interface HealthResponse {
  status: string;
  instance_id: string;
  server_now: string;
}

export interface UserProfile {
  id: string;
  public_id: string;
  username: string;
  nickname: string;
  avatar_media_id: string | null;
  avatar_url: string | null;
  available_balance: number;
  frozen_balance: number;
  created_at: string;
}

export interface MediaUploadResult {
  id: string;
  object_key: string;
  url: string;
  purpose: MediaPurpose;
  content_type: string;
  size_bytes: number;
}

export interface PublicUser {
  public_id: string;
  nickname: string;
  avatar_url: string | null;
}

export interface AuctionSummary {
  id: string;
  title: string;
  description: string;
  cover_url: string | null;
  seller: PublicUser;
  start_price: number;
  min_increment: number;
  current_price: number;
  next_min_bid: number;
  leader: PublicUser | null;
  bid_count: number;
  version: number;
  status: AuctionStatus;
  display_status: DisplayStatus;
  starts_at: string;
  end_at: string;
  max_end_at: string;
  created_at: string;
}

export interface BidItem {
  id: string;
  auction_id: string;
  bid_seq: number;
  bidder_public_id: string;
  bidder_nickname: string;
  amount: number;
  created_at: string;
}

export interface AuctionDetailSnapshot {
  auction: AuctionSummary;
  recent_bids: BidItem[];
  server_now: string;
  cache_hit?: boolean;
}

export interface PriceCurvePoint {
  bid_seq: number;
  amount: number;
  bidder_public_id: string;
  bidder_nickname: string;
  created_at: string;
}

export interface PlaceBidResult {
  bid: BidItem;
  auction_id: string;
  current_price: number;
  next_min_bid: number;
  bid_count: number;
  version: number;
  end_at: string;
  extended: boolean;
  idempotent: boolean;
}

export interface WalletHoldItem {
  id: string;
  auction_id: string;
  auction_title: string;
  amount: number;
  status: HoldStatus;
  updated_at: string;
}

export interface WalletLedgerItem {
  id: string;
  entry_type: LedgerEntryType;
  amount: number;
  available_after: number;
  frozen_after: number;
  ref_type: string;
  ref_id: string;
  created_at: string;
}

export interface WalletOverview {
  available_balance: number;
  frozen_balance: number;
  active_holds: WalletHoldItem[];
  recent_ledger: WalletLedgerItem[];
}

export interface MyBidItem {
  id: string;
  auction_id: string;
  auction_title: string;
  bid_seq: number;
  amount: number;
  current_price: number;
  is_leading: boolean;
  auction_status: AuctionStatus;
  display_status: DisplayStatus;
  created_at: string;
}

export interface OrderItem {
  id: string;
  auction_id: string;
  auction_title: string;
  cover_url: string | null;
  role: 'BUYER' | 'SELLER';
  counterparty: PublicUser;
  final_price: number;
  winning_bid_id: string;
  created_at: string;
}
