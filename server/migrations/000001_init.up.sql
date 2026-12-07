CREATE TABLE users (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    public_id CHAR(26) NOT NULL,
    username VARCHAR(64) NOT NULL,
    nickname VARCHAR(64) NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    avatar_media_id BIGINT UNSIGNED NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_users_public_id (public_id),
    UNIQUE KEY uq_users_username (username)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE media_objects (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    object_key VARCHAR(255) NOT NULL,
    owner_user_id BIGINT UNSIGNED NOT NULL,
    purpose ENUM('AUCTION_IMAGE', 'AVATAR') NOT NULL,
    content_type VARCHAR(100) NOT NULL,
    size_bytes BIGINT UNSIGNED NOT NULL,
    status ENUM('PENDING', 'ATTACHED') NOT NULL DEFAULT 'PENDING',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_media_objects_key (object_key),
    KEY idx_media_objects_owner_status (owner_user_id, status),
    KEY idx_media_objects_gc (status, created_at),
    CONSTRAINT fk_media_objects_owner FOREIGN KEY (owner_user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE wallets (
    user_id BIGINT UNSIGNED NOT NULL,
    available_balance BIGINT NOT NULL DEFAULT 0,
    frozen_balance BIGINT NOT NULL DEFAULT 0,
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (user_id),
    CONSTRAINT chk_wallets_available_nonneg CHECK (available_balance >= 0),
    CONSTRAINT chk_wallets_frozen_nonneg CHECK (frozen_balance >= 0),
    CONSTRAINT fk_wallets_user FOREIGN KEY (user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE auctions (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    seller_id BIGINT UNSIGNED NOT NULL,
    title VARCHAR(160) NOT NULL,
    description TEXT NOT NULL,
    cover_media_id BIGINT UNSIGNED NULL,
    start_price BIGINT NOT NULL,
    min_increment BIGINT NOT NULL,
    current_price BIGINT NOT NULL DEFAULT 0,
    leader_id BIGINT UNSIGNED NULL,
    bid_count BIGINT UNSIGNED NOT NULL DEFAULT 0,
    version BIGINT UNSIGNED NOT NULL DEFAULT 0,
    status ENUM('OPEN', 'SOLD', 'UNSOLD') NOT NULL DEFAULT 'OPEN',
    starts_at DATETIME(6) NOT NULL,
    end_at DATETIME(6) NOT NULL,
    max_end_at DATETIME(6) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY idx_auctions_due_settle (status, end_at),
    KEY idx_auctions_seller_created (seller_id, created_at DESC),
    KEY idx_auctions_created (created_at DESC),
    CONSTRAINT chk_auctions_start_price CHECK (start_price > 0),
    CONSTRAINT chk_auctions_min_increment CHECK (min_increment > 0),
    CONSTRAINT chk_auctions_current_price CHECK (current_price >= 0),
    CONSTRAINT chk_auctions_time_window CHECK (starts_at < end_at AND end_at <= max_end_at),
    CONSTRAINT fk_auctions_seller FOREIGN KEY (seller_id) REFERENCES users (id),
    CONSTRAINT fk_auctions_leader FOREIGN KEY (leader_id) REFERENCES users (id),
    CONSTRAINT fk_auctions_cover_media FOREIGN KEY (cover_media_id) REFERENCES media_objects (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE wallet_holds (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    auction_id BIGINT UNSIGNED NOT NULL,
    user_id BIGINT UNSIGNED NOT NULL,
    amount BIGINT NOT NULL,
    status ENUM('ACTIVE', 'RELEASED', 'CAPTURED') NOT NULL DEFAULT 'ACTIVE',
    active_auction_id BIGINT UNSIGNED GENERATED ALWAYS AS (IF(status = 'ACTIVE', auction_id, NULL)) STORED,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_wallet_holds_one_active_per_auction (active_auction_id),
    KEY idx_wallet_holds_user_status (user_id, status, updated_at DESC),
    KEY idx_wallet_holds_auction_user (auction_id, user_id),
    CONSTRAINT chk_wallet_holds_amount CHECK (amount > 0),
    CONSTRAINT fk_wallet_holds_auction FOREIGN KEY (auction_id) REFERENCES auctions (id),
    CONSTRAINT fk_wallet_holds_user FOREIGN KEY (user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE wallet_ledger (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id BIGINT UNSIGNED NOT NULL,
    entry_type ENUM('TOPUP', 'FREEZE', 'UNFREEZE', 'CAPTURE', 'CREDIT') NOT NULL,
    amount BIGINT NOT NULL,
    available_after BIGINT NOT NULL,
    frozen_after BIGINT NOT NULL,
    ref_type VARCHAR(32) NOT NULL,
    ref_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY idx_wallet_ledger_user_id (user_id, id DESC),
    KEY idx_wallet_ledger_ref (ref_type, ref_id),
    CONSTRAINT chk_wallet_ledger_amount CHECK (amount > 0),
    CONSTRAINT chk_wallet_ledger_available_after CHECK (available_after >= 0),
    CONSTRAINT chk_wallet_ledger_frozen_after CHECK (frozen_after >= 0),
    CONSTRAINT fk_wallet_ledger_user FOREIGN KEY (user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE bids (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    auction_id BIGINT UNSIGNED NOT NULL,
    bid_seq BIGINT UNSIGNED NOT NULL,
    bidder_id BIGINT UNSIGNED NOT NULL,
    bidder_public_id CHAR(26) NOT NULL,
    bidder_nickname_snapshot VARCHAR(64) NOT NULL,
    amount BIGINT NOT NULL,
    request_id VARCHAR(64) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_bids_idempotency (auction_id, bidder_id, request_id),
    UNIQUE KEY uq_bids_auction_seq (auction_id, bid_seq),
    KEY idx_bids_bidder_created (bidder_id, created_at DESC),
    CONSTRAINT chk_bids_amount CHECK (amount > 0),
    CONSTRAINT fk_bids_auction FOREIGN KEY (auction_id) REFERENCES auctions (id),
    CONSTRAINT fk_bids_bidder FOREIGN KEY (bidder_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE orders (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    auction_id BIGINT UNSIGNED NOT NULL,
    buyer_id BIGINT UNSIGNED NOT NULL,
    seller_id BIGINT UNSIGNED NOT NULL,
    final_price BIGINT NOT NULL,
    winning_bid_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_orders_auction (auction_id),
    KEY idx_orders_buyer_created (buyer_id, created_at DESC),
    KEY idx_orders_seller_created (seller_id, created_at DESC),
    CONSTRAINT chk_orders_final_price CHECK (final_price > 0),
    CONSTRAINT fk_orders_auction FOREIGN KEY (auction_id) REFERENCES auctions (id),
    CONSTRAINT fk_orders_buyer FOREIGN KEY (buyer_id) REFERENCES users (id),
    CONSTRAINT fk_orders_seller FOREIGN KEY (seller_id) REFERENCES users (id),
    CONSTRAINT fk_orders_winning_bid FOREIGN KEY (winning_bid_id) REFERENCES bids (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE auction_events (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    auction_id BIGINT UNSIGNED NOT NULL,
    seq BIGINT UNSIGNED NOT NULL,
    event_type ENUM('BID_PLACED', 'AUCTION_SOLD', 'AUCTION_UNSOLD') NOT NULL,
    payload JSON NOT NULL,
    published_at DATETIME(6) NULL,
    lease_until DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_auction_events_seq (auction_id, seq),
    KEY idx_auction_events_unpublished (published_at, lease_until, created_at),
    CONSTRAINT fk_auction_events_auction FOREIGN KEY (auction_id) REFERENCES auctions (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
