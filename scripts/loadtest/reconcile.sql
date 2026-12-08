-- BidFlow post-loadtest MySQL financial conservation & concurrency audit
-- Expected result: violations = 0 for all 4 checks

SELECT 'negative_wallet_count' AS check_name, COUNT(*) AS violations
FROM wallets
WHERE available_balance < 0 OR frozen_balance < 0;

SELECT 'multi_active_hold_auctions' AS check_name, COUNT(*) AS violations
FROM (
    SELECT auction_id
    FROM wallet_holds
    WHERE status = 'ACTIVE'
    GROUP BY auction_id
    HAVING COUNT(*) > 1
) t;

SELECT 'frozen_balance_mismatch_users' AS check_name, COUNT(*) AS violations
FROM wallets w
LEFT JOIN (
    SELECT user_id, COALESCE(SUM(amount), 0) AS active_sum
    FROM wallet_holds
    WHERE status = 'ACTIVE'
    GROUP BY user_id
) h ON w.user_id = h.user_id
WHERE w.frozen_balance <> COALESCE(h.active_sum, 0);

SELECT 'auction_bid_count_mismatch' AS check_name, COUNT(*) AS violations
FROM auctions a
LEFT JOIN (
    SELECT auction_id, COUNT(*) AS cnt
    FROM bids
    GROUP BY auction_id
) b ON a.id = b.auction_id
WHERE a.bid_count <> COALESCE(b.cnt, 0);
