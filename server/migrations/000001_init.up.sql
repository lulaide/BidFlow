CREATE TABLE users (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    public_id CHAR(26) NOT NULL COMMENT '对外公开标识（ULID），避免暴露自增主键',
    username VARCHAR(64) NOT NULL,
    nickname VARCHAR(64) NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    avatar_media_id BIGINT UNSIGNED NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_users_public_id (public_id),
    UNIQUE KEY uq_users_username (username)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户账号表';

CREATE TABLE media_objects (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    object_key VARCHAR(255) NOT NULL COMMENT 'SeaweedFS S3 不可变对象路径',
    owner_user_id BIGINT UNSIGNED NOT NULL,
    purpose ENUM('AUCTION_IMAGE', 'AVATAR') NOT NULL COMMENT '用途：拍品图 / 头像',
    content_type VARCHAR(100) NOT NULL,
    size_bytes BIGINT UNSIGNED NOT NULL,
    status ENUM('PENDING', 'ATTACHED') NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING 待绑定（超期由 Worker 清理）/ ATTACHED 已绑定',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_media_objects_key (object_key),
    KEY idx_media_objects_owner_status (owner_user_id, status),
    KEY idx_media_objects_gc (status, created_at),
    CONSTRAINT fk_media_objects_owner FOREIGN KEY (owner_user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='媒体对象元数据与归属表';

CREATE TABLE wallets (
    user_id BIGINT UNSIGNED NOT NULL,
    available_balance BIGINT NOT NULL DEFAULT 0 COMMENT '可用余额（单位：分）',
    frozen_balance BIGINT NOT NULL DEFAULT 0 COMMENT '竞拍冻结余额（单位：分）',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (user_id),
    CONSTRAINT chk_wallets_available_nonneg CHECK (available_balance >= 0),
    CONSTRAINT chk_wallets_frozen_nonneg CHECK (frozen_balance >= 0),
    CONSTRAINT fk_wallets_user FOREIGN KEY (user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户站内虚拟钱包表';

CREATE TABLE auctions (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    seller_id BIGINT UNSIGNED NOT NULL,
    title VARCHAR(160) NOT NULL,
    description TEXT NOT NULL,
    cover_media_id BIGINT UNSIGNED NULL,
    start_price BIGINT NOT NULL COMMENT '起拍价（单位：分）',
    min_increment BIGINT NOT NULL COMMENT '最小加价幅度（单位：分）',
    current_price BIGINT NOT NULL DEFAULT 0 COMMENT '当前最高价（单位：分，无人出价为 0）',
    leader_id BIGINT UNSIGNED NULL COMMENT '当前领先买家 ID',
    bid_count BIGINT UNSIGNED NOT NULL DEFAULT 0,
    version BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '状态版本号，与最新 auction_events.seq 一致',
    status ENUM('OPEN', 'SOLD', 'UNSOLD') NOT NULL DEFAULT 'OPEN' COMMENT 'OPEN 未结拍 / SOLD 已成交 / UNSOLD 已流拍',
    starts_at DATETIME(6) NOT NULL,
    end_at DATETIME(6) NOT NULL COMMENT '计划结拍时间（防狙击延时可顺延）',
    max_end_at DATETIME(6) NOT NULL COMMENT '允许延时的最晚结拍上限',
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='拍卖场次与拍品表';

CREATE TABLE wallet_holds (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    auction_id BIGINT UNSIGNED NOT NULL,
    user_id BIGINT UNSIGNED NOT NULL,
    amount BIGINT NOT NULL COMMENT '冻结金额（单位：分）',
    status ENUM('ACTIVE', 'RELEASED', 'CAPTURED') NOT NULL DEFAULT 'ACTIVE' COMMENT 'ACTIVE 冻结中 / RELEASED 被反超释放 / CAPTURED 结拍核销',
    active_auction_id BIGINT UNSIGNED GENERATED ALWAYS AS (IF(status = 'ACTIVE', auction_id, NULL)) STORED COMMENT '生成列：仅 ACTIVE 时非空，配合唯一索引强制每场最多一条有效冻结',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_wallet_holds_one_active_per_auction (active_auction_id),
    KEY idx_wallet_holds_user_status (user_id, status, updated_at DESC),
    KEY idx_wallet_holds_auction_user (auction_id, user_id),
    CONSTRAINT chk_wallet_holds_amount CHECK (amount > 0),
    CONSTRAINT fk_wallet_holds_auction FOREIGN KEY (auction_id) REFERENCES auctions (id),
    CONSTRAINT fk_wallet_holds_user FOREIGN KEY (user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='竞拍资金冻结明细表';

CREATE TABLE wallet_ledger (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id BIGINT UNSIGNED NOT NULL,
    entry_type ENUM('TOPUP', 'FREEZE', 'UNFREEZE', 'CAPTURE', 'CREDIT') NOT NULL COMMENT '充值 / 冻结 / 解冻 / 成交扣款 / 卖家入账',
    amount BIGINT NOT NULL COMMENT '变动金额（单位：分）',
    available_after BIGINT NOT NULL COMMENT '变动后可用余额快照（单位：分）',
    frozen_after BIGINT NOT NULL COMMENT '变动后冻结余额快照（单位：分）',
    ref_type VARCHAR(32) NOT NULL COMMENT '关联业务类型（BID / ORDER / TOPUP）',
    ref_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY idx_wallet_ledger_user_id (user_id, id DESC),
    KEY idx_wallet_ledger_ref (ref_type, ref_id),
    CONSTRAINT chk_wallet_ledger_amount CHECK (amount > 0),
    CONSTRAINT chk_wallet_ledger_available_after CHECK (available_after >= 0),
    CONSTRAINT chk_wallet_ledger_frozen_after CHECK (frozen_after >= 0),
    CONSTRAINT fk_wallet_ledger_user FOREIGN KEY (user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='钱包资金流水表（对账审计）';

CREATE TABLE bids (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    auction_id BIGINT UNSIGNED NOT NULL,
    bid_seq BIGINT UNSIGNED NOT NULL COMMENT '场次内连续递增的成功出价序号',
    bidder_id BIGINT UNSIGNED NOT NULL,
    bidder_public_id CHAR(26) NOT NULL COMMENT '出价买家公开标识快照',
    bidder_nickname_snapshot VARCHAR(64) NOT NULL COMMENT '出价时昵称快照',
    amount BIGINT NOT NULL COMMENT '出价金额（单位：分）',
    request_id VARCHAR(64) NOT NULL COMMENT '客户端幂等键（同场同人防重）',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_bids_idempotency (auction_id, bidder_id, request_id),
    UNIQUE KEY uq_bids_auction_seq (auction_id, bid_seq),
    KEY idx_bids_bidder_created (bidder_id, created_at DESC),
    CONSTRAINT chk_bids_amount CHECK (amount > 0),
    CONSTRAINT fk_bids_auction FOREIGN KEY (auction_id) REFERENCES auctions (id),
    CONSTRAINT fk_bids_bidder FOREIGN KEY (bidder_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='已确认出价历史表';

CREATE TABLE orders (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    auction_id BIGINT UNSIGNED NOT NULL,
    buyer_id BIGINT UNSIGNED NOT NULL,
    seller_id BIGINT UNSIGNED NOT NULL,
    final_price BIGINT NOT NULL COMMENT '最终成交价（单位：分）',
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='拍卖成交订单表';

CREATE TABLE auction_events (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    auction_id BIGINT UNSIGNED NOT NULL,
    seq BIGINT UNSIGNED NOT NULL COMMENT '场次内单调事件序号（用作 SSE Last-Event-ID）',
    event_type ENUM('BID_PLACED', 'AUCTION_SOLD', 'AUCTION_UNSOLD') NOT NULL COMMENT '新出价 / 结拍成交 / 结拍流拍',
    payload JSON NOT NULL COMMENT '下发给 SSE 的完整事件快照',
    published_at DATETIME(6) NULL COMMENT '已广播到 Redis 的时间，NULL 表示待 Worker 兜底补发',
    lease_until DATETIME(6) NULL COMMENT 'Worker 抢占补发租约到期时间',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_auction_events_seq (auction_id, seq),
    KEY idx_auction_events_unpublished (published_at, lease_until, created_at),
    CONSTRAINT fk_auction_events_auction FOREIGN KEY (auction_id) REFERENCES auctions (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='场次统一事件流表（兼作 Outbox 与 SSE 重放日志）';
