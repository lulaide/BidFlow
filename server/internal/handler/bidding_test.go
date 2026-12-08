package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"bidflow/internal/config"
	"bidflow/internal/handler"
	"bidflow/internal/model"
	"bidflow/internal/service"
	"bidflow/internal/store"
	"github.com/gin-gonic/gin"
)

func TestBiddingCacheRankAndConcurrency(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	ctx := context.Background()
	db, err := store.OpenMySQL(ctx, cfg.MySQLDSN)
	if err != nil {
		t.Skipf("mysql not reachable: %v", err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })

	rdb, err := store.OpenRedis(ctx, cfg.RedisAddr, cfg.RedisPass, cfg.RedisDB)
	if err != nil {
		t.Skipf("redis not reachable: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })

	s3Store, err := store.NewSeaweedS3Store(ctx, store.S3Config{
		Endpoint:  cfg.S3Endpoint,
		Region:    cfg.S3Region,
		Bucket:    cfg.S3Bucket,
		AccessKey: cfg.S3AccessKey,
		SecretKey: cfg.S3SecretKey,
	})
	if err != nil {
		t.Fatalf("init s3: %v", err)
	}
	if err := s3Store.EnsureBucket(ctx); err != nil {
		t.Skipf("seaweedfs not reachable: %v", err)
	}

	userStore := store.NewUserStore(db)
	auctionStore := store.NewAuctionStore(db)
	bidStore := store.NewBidStore(db)
	walletStore := store.NewWalletStore(db)

	sessionStore := store.NewRedisSessionStore(rdb)
	auctionCache := store.NewAuctionCache(rdb)
	rateLimiter := store.NewHybridRateLimiter(rdb)

	const initialBalance int64 = 1_000_000 // ¥10,000
	authSvc := service.NewAuthService(userStore, sessionStore, time.Hour, initialBalance)
	mediaSvc := service.NewMediaService(userStore, s3Store)
	auctionSvc := service.NewAuctionService(db, auctionStore, auctionCache)
	bidSvc := service.NewBidService(bidStore, auctionCache, rateLimiter, nil, service.BidRateConfig{
		UserLimit:       100,
		PerAuctionLimit: 100,
		Window:          5 * time.Second,
	})
	walletSvc := service.NewWalletService(walletStore)

	router := handler.NewRouter(handler.RouterDeps{
		InstanceID:     "api-test",
		AllowedOrigins: []string{"http://localhost:8080"},
		SessionTTL:     time.Hour,
		ReadinessCheck: sqlDB.PingContext,
		Sessions:       sessionStore,
		AuthService:    authSvc,
		MediaService:   mediaSvc,
		AuctionService: auctionSvc,
		BidService:     bidSvc,
		WalletService:  walletSvc,
	})

	tag := sanitizeSuffix(time.Now().UTC().Format("150405.000"))
	usernames := make([]string, 0, 8)
	var createdAuctionIDs []uint64
	var uploadedKeys []string

	registerUser := func(prefix, nick string) (uint64, *http.Cookie) {
		uname := fmt.Sprintf("%s_%s", prefix, tag)
		usernames = append(usernames, uname)
		resp := doJSON(router, http.MethodPost, "/api/auth/register", map[string]any{
			"username": uname,
			"nickname": nick,
			"password": "password123",
		}, nil, "http://localhost:8080")
		if resp.Code != http.StatusCreated {
			t.Fatalf("register %s failed (%d): %s", uname, resp.Code, resp.Body.String())
		}
		var body struct {
			User model.UserProfile `json:"user"`
		}
		mustDecode(t, resp.Body.Bytes(), &body)
		uid, _ := strconv.ParseUint(body.User.ID, 10, 64)
		return uid, findCookie(resp.Result().Cookies(), handler.SessionCookieName)
	}

	t.Cleanup(func() {
		for _, aid := range createdAuctionIDs {
			_ = auctionCache.InvalidateDetail(context.Background(), aid)
			_ = auctionCache.RemoveFromHotRank(context.Background(), aid)
		}
		for _, k := range uploadedKeys {
			_ = s3Store.DeleteObject(context.Background(), k)
		}
		if len(createdAuctionIDs) > 0 {
			_ = db.Where("auction_id IN ?", createdAuctionIDs).Delete(&model.AuctionEvent{}).Error
			_ = db.Where("auction_id IN ?", createdAuctionIDs).Delete(&model.Order{}).Error
			_ = db.Where("auction_id IN ?", createdAuctionIDs).Delete(&model.WalletHold{}).Error
			_ = db.Where("auction_id IN ?", createdAuctionIDs).Delete(&model.Bid{}).Error
			_ = db.Where("id IN ?", createdAuctionIDs).Delete(&model.Auction{}).Error
		}
		if len(usernames) > 0 {
			var users []model.User
			if err := db.Where("username IN ?", usernames).Find(&users).Error; err == nil && len(users) > 0 {
				ids := make([]uint64, 0, len(users))
				for _, u := range users {
					ids = append(ids, u.ID)
				}
				_ = db.Model(&model.User{}).Where("id IN ?", ids).Update("avatar_media_id", nil).Error
				_ = db.Where("owner_user_id IN ?", ids).Delete(&model.MediaObject{}).Error
				_ = db.Where("user_id IN ?", ids).Delete(&model.WalletLedger{}).Error
				_ = db.Where("user_id IN ?", ids).Delete(&model.Wallet{}).Error
				_ = db.Where("id IN ?", ids).Delete(&model.User{}).Error
			}
		}
	})

	_, sellerCookie := registerUser("seller", "Seller")
	buyer1ID, buyer1Cookie := registerUser("b1", "Buyer1")

	// 1. Upload auction cover image and create an UPCOMING auction
	upResp := doMultipartUpload(t, router, "/api/media/upload", "AUCTION_IMAGE", "cover.png", makeTestPNG(t), sellerCookie)
	if upResp.Code != http.StatusCreated {
		t.Fatalf("upload auction cover failed: %d %s", upResp.Code, upResp.Body.String())
	}
	var upBody struct {
		Media model.MediaUploadResult `json:"media"`
	}
	mustDecode(t, upResp.Body.Bytes(), &upBody)
	uploadedKeys = append(uploadedKeys, upBody.Media.ObjectKey)

	now := time.Now().UTC()
	upcomingResp := doJSON(router, http.MethodPost, "/api/auctions", map[string]any{
		"title":          "Scheduled Rare Camera",
		"description":    "Mint condition vintage Leica",
		"cover_media_id": upBody.Media.ID,
		"start_price":    10000,
		"min_increment":  1000,
		"starts_at":      now.Add(5 * time.Minute).Format(time.RFC3339),
		"end_at":         now.Add(30 * time.Minute).Format(time.RFC3339),
	}, sellerCookie, "http://localhost:8080")
	if upcomingResp.Code != http.StatusCreated {
		t.Fatalf("create upcoming auction failed: %d %s", upcomingResp.Code, upcomingResp.Body.String())
	}
	var upcomingSnap model.AuctionDetailSnapshot
	mustDecode(t, upcomingResp.Body.Bytes(), &upcomingSnap)
	if len(upcomingSnap.Auction.ID) != 26 {
		t.Fatalf("expected 26-char ULID public_id, got %q", upcomingSnap.Auction.ID)
	}
	upcomingID, err := auctionSvc.ResolvePublicID(ctx, upcomingSnap.Auction.ID)
	if err != nil {
		t.Fatalf("resolve upcoming public_id: %v", err)
	}
	createdAuctionIDs = append(createdAuctionIDs, upcomingID)

	if upcomingSnap.Auction.DisplayStatus != model.DisplayStatusUpcoming {
		t.Fatalf("expected UPCOMING display status, got %s", upcomingSnap.Auction.DisplayStatus)
	}

	// Bidding on UPCOMING auction must fail with 409 AUCTION_NOT_STARTED
	earlyBid := doJSON(router, http.MethodPost, "/api/auctions/"+upcomingSnap.Auction.ID+"/bids", map[string]any{
		"amount":     10000,
		"request_id": "early-1",
	}, buyer1Cookie, "http://localhost:8080")
	if earlyBid.Code != http.StatusConflict || !strings.Contains(earlyBid.Body.String(), "AUCTION_NOT_STARTED") {
		t.Fatalf("expected 409 AUCTION_NOT_STARTED, got %d: %s", earlyBid.Code, earlyBid.Body.String())
	}

	// 2. Create a LIVE auction (with 15s remaining to also verify anti-sniping soft-close)
	snipeResp := doJSON(router, http.MethodPost, "/api/auctions", map[string]any{
		"title":              "Anti-Snipe Watch",
		"description":        "Triggers +30s extension",
		"start_price":        10000,
		"min_increment":      1000,
		"end_at":             now.Add(15 * time.Second).Format(time.RFC3339),
		"enable_anti_snipe":  true,
		"max_extend_seconds": 120,
	}, sellerCookie, "http://localhost:8080")
	if snipeResp.Code != http.StatusCreated {
		t.Fatalf("create snipe auction failed: %d %s", snipeResp.Code, snipeResp.Body.String())
	}
	var snipeSnap model.AuctionDetailSnapshot
	mustDecode(t, snipeResp.Body.Bytes(), &snipeSnap)
	if len(snipeSnap.Auction.ID) != 26 {
		t.Fatalf("expected 26-char ULID public_id, got %q", snipeSnap.Auction.ID)
	}
	snipeID, err := auctionSvc.ResolvePublicID(ctx, snipeSnap.Auction.ID)
	if err != nil {
		t.Fatalf("resolve snipe public_id: %v", err)
	}
	createdAuctionIDs = append(createdAuctionIDs, snipeID)

	// Seller cannot bid on own auction -> 403
	selfBid := doJSON(router, http.MethodPost, "/api/auctions/"+snipeSnap.Auction.ID+"/bids", map[string]any{
		"amount":     10000,
		"request_id": "self-1",
	}, sellerCookie, "http://localhost:8080")
	if selfBid.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on self-bid, got %d: %s", selfBid.Code, selfBid.Body.String())
	}

	// 3. Cache-Aside: miss -> hit -> null cache on missing ID
	d1 := doJSON(router, http.MethodGet, "/api/auctions/"+snipeSnap.Auction.ID, nil, nil, "")
	var snap1 model.AuctionDetailSnapshot
	mustDecode(t, d1.Body.Bytes(), &snap1)
	if snap1.CacheHit {
		t.Fatalf("expected first detail read to miss cache")
	}
	d2 := doJSON(router, http.MethodGet, "/api/auctions/"+snipeSnap.Auction.ID, nil, nil, "")
	var snap2 model.AuctionDetailSnapshot
	mustDecode(t, d2.Body.Bytes(), &snap2)
	if !snap2.CacheHit {
		t.Fatalf("expected second detail read to hit Redis cache")
	}
	notFound1 := doJSON(router, http.MethodGet, "/api/auctions/00000000000000000000000000", nil, nil, "")
	notFound2 := doJSON(router, http.MethodGet, "/api/auctions/00000000000000000000000000", nil, nil, "")
	numericIDResp := doJSON(router, http.MethodGet, "/api/auctions/"+strconv.FormatUint(snipeID, 10), nil, nil, "")
	if notFound1.Code != http.StatusNotFound || notFound2.Code != http.StatusNotFound || numericIDResp.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on missing/numeric auction id, got %d / %d / %d", notFound1.Code, notFound2.Code, numericIDResp.Code)
	}

	// 4. First bid triggers anti-snipe extension + invalidates cache; idempotent retry & same-leader diff freeze
	bid1 := doJSON(router, http.MethodPost, "/api/auctions/"+snipeSnap.Auction.ID+"/bids", map[string]any{
		"amount":     10000,
		"request_id": "req-1",
	}, buyer1Cookie, "http://localhost:8080")
	if bid1.Code != http.StatusCreated {
		t.Fatalf("first bid failed: %d %s", bid1.Code, bid1.Body.String())
	}
	var bid1Res model.PlaceBidResult
	mustDecode(t, bid1.Body.Bytes(), &bid1Res)
	if !bid1Res.Extended {
		t.Fatalf("expected anti-snipe extension when bidding with <=30s left")
	}

	// Cache was invalidated after bid -> next GET must miss and show updated price 10000
	d3 := doJSON(router, http.MethodGet, "/api/auctions/"+snipeSnap.Auction.ID, nil, nil, "")
	var snap3 model.AuctionDetailSnapshot
	mustDecode(t, d3.Body.Bytes(), &snap3)
	if snap3.CacheHit || snap3.Auction.CurrentPrice != 10000 {
		t.Fatalf("expected invalidated cache with fresh price 10000, got cache_hit=%v price=%d", snap3.CacheHit, snap3.Auction.CurrentPrice)
	}

	// Idempotent retry (same request_id, same amount) -> 200 OK
	idemResp := doJSON(router, http.MethodPost, "/api/auctions/"+snipeSnap.Auction.ID+"/bids", map[string]any{
		"amount":     10000,
		"request_id": "req-1",
	}, buyer1Cookie, "http://localhost:8080")
	if idemResp.Code != http.StatusOK {
		t.Fatalf("expected 200 on idempotent retry, got %d: %s", idemResp.Code, idemResp.Body.String())
	}
	var idemRes model.PlaceBidResult
	mustDecode(t, idemResp.Body.Bytes(), &idemRes)
	if !idemRes.Idempotent {
		t.Fatalf("expected idempotent=true on retry")
	}

	// Idempotency conflict (same request_id, different amount) -> 409
	conflictResp := doJSON(router, http.MethodPost, "/api/auctions/"+snipeSnap.Auction.ID+"/bids", map[string]any{
		"amount":     12000,
		"request_id": "req-1",
	}, buyer1Cookie, "http://localhost:8080")
	if conflictResp.Code != http.StatusConflict || !strings.Contains(conflictResp.Body.String(), "IDEMPOTENCY_CONFLICT") {
		t.Fatalf("expected 409 IDEMPOTENCY_CONFLICT, got %d: %s", conflictResp.Code, conflictResp.Body.String())
	}

	// Same leader raises own bid from 10000 -> 15000 (must freeze only +5000 diff!)
	raiseResp := doJSON(router, http.MethodPost, "/api/auctions/"+snipeSnap.Auction.ID+"/bids", map[string]any{
		"amount":     15000,
		"request_id": "req-2",
	}, buyer1Cookie, "http://localhost:8080")
	if raiseResp.Code != http.StatusCreated {
		t.Fatalf("same-leader raise failed: %d %s", raiseResp.Code, raiseResp.Body.String())
	}
	var b1Wallet model.Wallet
	if err := db.First(&b1Wallet, buyer1ID).Error; err != nil {
		t.Fatalf("query buyer1 wallet: %v", err)
	}
	if b1Wallet.FrozenBalance != 15000 || b1Wallet.AvailableBalance != initialBalance-15000 {
		t.Fatalf("expected buyer1 frozen=15000 available=%d, got frozen=%d available=%d",
			initialBalance-15000, b1Wallet.FrozenBalance, b1Wallet.AvailableBalance)
	}

	// 5. High-concurrency race test: 6 buyers x 5 goroutines = 30 concurrent bids on one live auction
	raceResp := doJSON(router, http.MethodPost, "/api/auctions", map[string]any{
		"title":         "High Concurrency Race Item",
		"description":   "30 goroutines racing to bid",
		"start_price":   10000,
		"min_increment": 500,
		"end_at":        now.Add(20 * time.Minute).Format(time.RFC3339),
	}, sellerCookie, "http://localhost:8080")
	if raceResp.Code != http.StatusCreated {
		t.Fatalf("create race auction failed: %d %s", raceResp.Code, raceResp.Body.String())
	}
	var raceSnap model.AuctionDetailSnapshot
	mustDecode(t, raceResp.Body.Bytes(), &raceSnap)
	raceAuctionID, err := auctionSvc.ResolvePublicID(ctx, raceSnap.Auction.ID)
	if err != nil {
		t.Fatalf("resolve race public_id: %v", err)
	}
	createdAuctionIDs = append(createdAuctionIDs, raceAuctionID)

	type buyerCred struct {
		id     uint64
		cookie *http.Cookie
	}
	buyers := make([]buyerCred, 0, 6)
	for i := 0; i < 6; i++ {
		uid, ck := registerUser(fmt.Sprintf("r%d", i), fmt.Sprintf("Racer%d", i))
		buyers = append(buyers, buyerCred{id: uid, cookie: ck})
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded := 0
	unexpectedErrs := make([]string, 0)

	for bi, b := range buyers {
		for step := 0; step < 5; step++ {
			wg.Add(1)
			amount := int64(10000 + (step*6+bi)*500)
			reqID := fmt.Sprintf("race-%d-%d", bi, step)
			go func(cred buyerCred, amt int64, rid string) {
				defer wg.Done()
				resp := doJSON(router, http.MethodPost, "/api/auctions/"+raceSnap.Auction.ID+"/bids", map[string]any{
					"amount":     amt,
					"request_id": rid,
				}, cred.cookie, "http://localhost:8080")
				mu.Lock()
				defer mu.Unlock()
				switch resp.Code {
				case http.StatusCreated:
					succeeded++
				case http.StatusConflict:
					if !strings.Contains(resp.Body.String(), "BID_TOO_LOW") {
						unexpectedErrs = append(unexpectedErrs, fmt.Sprintf("unexpected 409: %s", resp.Body.String()))
					}
				default:
					unexpectedErrs = append(unexpectedErrs, fmt.Sprintf("status %d: %s", resp.Code, resp.Body.String()))
				}
			}(b, amount, reqID)
		}
	}
	wg.Wait()

	if len(unexpectedErrs) > 0 {
		t.Fatalf("concurrent race had unexpected errors (deadlocks/5xx): %v", unexpectedErrs)
	}
	if succeeded == 0 {
		t.Fatalf("expected at least 1 successful bid in concurrency race")
	}

	// Verify strict auction, event, hold, and wallet conservation invariants!
	var finalAuction model.Auction
	if err := db.First(&finalAuction, raceAuctionID).Error; err != nil {
		t.Fatalf("load final race auction: %v", err)
	}
	if int(finalAuction.BidCount) != succeeded || finalAuction.Version != finalAuction.BidCount {
		t.Fatalf("bid_count=%d version=%d succeeded=%d mismatch", finalAuction.BidCount, finalAuction.Version, succeeded)
	}

	var eventCount int64
	db.Model(&model.AuctionEvent{}).Where("auction_id = ?", raceAuctionID).Count(&eventCount)
	if uint64(eventCount) != finalAuction.Version {
		t.Fatalf("expected %d auction_events, got %d", finalAuction.Version, eventCount)
	}

	var activeHolds []model.WalletHold
	db.Where("auction_id = ? AND status = ?", raceAuctionID, model.HoldStatusActive).Find(&activeHolds)
	if len(activeHolds) != 1 || activeHolds[0].Amount != finalAuction.CurrentPrice || activeHolds[0].UserID != *finalAuction.LeaderID {
		t.Fatalf("expected single active hold matching leader & price, got %+v", activeHolds)
	}

	for _, b := range buyers {
		var w model.Wallet
		if err := db.First(&w, b.id).Error; err != nil {
			t.Fatalf("load buyer %d wallet: %v", b.id, err)
		}
		var sumActive int64
		db.Model(&model.WalletHold{}).
			Where("user_id = ? AND status = ?", b.id, model.HoldStatusActive).
			Select("COALESCE(SUM(amount), 0)").Scan(&sumActive)

		if w.FrozenBalance != sumActive {
			t.Fatalf("wallet invariant violated for user %d: frozen=%d != active_holds=%d", b.id, w.FrozenBalance, sumActive)
		}
		if w.AvailableBalance+w.FrozenBalance != initialBalance {
			t.Fatalf("money conservation violated for user %d: avail=%d + frozen=%d != %d", b.id, w.AvailableBalance, w.FrozenBalance, initialBalance)
		}
	}

	// 6. ZSET Hot Leaderboard reflects our bid auctions
	hotResp := doJSON(router, http.MethodGet, "/api/auctions/hot?limit=10", nil, nil, "")
	if hotResp.Code != http.StatusOK {
		t.Fatalf("GET /api/auctions/hot failed: %d %s", hotResp.Code, hotResp.Body.String())
	}
	var hotBody struct {
		Items  []model.AuctionSummary `json:"items"`
		Source string                 `json:"source"`
	}
	mustDecode(t, hotResp.Body.Bytes(), &hotBody)
	if hotBody.Source != "redis_zset" || len(hotBody.Items) == 0 {
		t.Fatalf("expected non-empty redis_zset hot leaderboard, got source=%s len=%d", hotBody.Source, len(hotBody.Items))
	}

	// 7. Price curve through=1 returns exact 1 point
	curveResp := doJSON(router, http.MethodGet, "/api/auctions/"+raceSnap.Auction.ID+"/curve?through=1", nil, nil, "")
	if curveResp.Code != http.StatusOK {
		t.Fatalf("GET curve failed: %d %s", curveResp.Code, curveResp.Body.String())
	}
	var curveBody struct {
		Points []model.PriceCurvePoint `json:"points"`
	}
	mustDecode(t, curveResp.Body.Bytes(), &curveBody)
	if len(curveBody.Points) != 1 || curveBody.Points[0].BidSeq != 1 {
		t.Fatalf("expected 1 curve point for through=1, got %+v", curveBody.Points)
	}

	// 8. Wallet overview & demo top-up
	topUpResp := doJSON(router, http.MethodPost, "/api/wallet/topup", map[string]any{
		"amount": 50000,
	}, buyer1Cookie, "http://localhost:8080")
	if topUpResp.Code != http.StatusOK {
		t.Fatalf("wallet topup failed: %d %s", topUpResp.Code, topUpResp.Body.String())
	}
	var walletOverview model.WalletOverview
	mustDecode(t, topUpResp.Body.Bytes(), &walletOverview)
	if walletOverview.AvailableBalance != initialBalance-15000+50000 || len(walletOverview.ActiveHolds) != 1 {
		t.Fatalf("unexpected wallet overview after topup: %+v", walletOverview)
	}

	// 9. Rate limiter: Redis Lua blocks 3rd call (limit=2/5s) AND local fallback blocks when Redis is nil
	tightRedisLimiter := store.NewHybridRateLimiter(rdb)
	rlKey := "test-rl-" + tag
	if !tightRedisLimiter.Allow(ctx, rlKey, 2, 5*time.Second) ||
		!tightRedisLimiter.Allow(ctx, rlKey, 2, 5*time.Second) ||
		tightRedisLimiter.Allow(ctx, rlKey, 2, 5*time.Second) {
		t.Fatalf("expected Redis Lua rate limiter to allow 2 and block 3rd")
	}
	localFallbackLimiter := store.NewHybridRateLimiter(nil)
	if !localFallbackLimiter.Allow(ctx, rlKey, 2, 5*time.Second) ||
		!localFallbackLimiter.Allow(ctx, rlKey, 2, 5*time.Second) ||
		localFallbackLimiter.Allow(ctx, rlKey, 2, 5*time.Second) {
		t.Fatalf("expected local fallback rate limiter to allow 2 and block 3rd")
	}

	// 10. Observability: /readyz and /metrics
	readyResp := doJSON(router, http.MethodGet, "/readyz", nil, nil, "")
	if readyResp.Code != http.StatusOK {
		t.Fatalf("expected 200 on /readyz, got %d: %s", readyResp.Code, readyResp.Body.String())
	}
	metricsResp := doJSON(router, http.MethodGet, "/metrics", nil, nil, "")
	if metricsResp.Code != http.StatusOK {
		t.Fatalf("expected 200 on /metrics, got %d", metricsResp.Code)
	}
	metricsText := metricsResp.Body.String()
	for _, metricName := range []string{
		"bidflow_http_requests_total",
		"bidflow_bids_total",
		"bidflow_cache_requests_total",
		"bidflow_ratelimit_total",
	} {
		if !strings.Contains(metricsText, metricName) {
			t.Fatalf("expected /metrics to expose %s", metricName)
		}
	}
}
