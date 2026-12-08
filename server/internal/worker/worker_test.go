package worker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strconv"
	"testing"
	"time"

	"bidflow/internal/config"
	"bidflow/internal/model"
	"bidflow/internal/service"
	"bidflow/internal/store"
	"bidflow/internal/worker"
	"github.com/redis/go-redis/v9"
)

func TestWorkerSettlementOutboxAndMediaGC(t *testing.T) {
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
	eventStore := store.NewEventStore(db)
	settleStore := store.NewSettleStore(db)
	mediaGCStore := store.NewMediaGCStore(db)

	sessionStore := store.NewRedisSessionStore(rdb)
	auctionCache := store.NewAuctionCache(rdb)
	eventBus := store.NewRedisEventBus(rdb, eventStore)

	const initialBalance int64 = 1_000_000
	authSvc := service.NewAuthService(userStore, sessionStore, time.Hour, initialBalance)
	mediaSvc := service.NewMediaService(userStore, s3Store)
	auctionSvc := service.NewAuctionService(db, auctionStore, auctionCache)
	bidSvc := service.NewBidService(bidStore, auctionCache, nil, eventBus, service.BidRateConfig{})
	settleSvc := service.NewSettleService(settleStore, auctionCache, eventBus)
	mediaGCSvc := service.NewMediaGCService(mediaGCStore, s3Store)

	runner := worker.NewRunner(settleSvc, eventStore, eventBus, mediaGCSvc, worker.Options{
		OutboxGrace: 1 * time.Second,
		OutboxLease: 5 * time.Second,
		BatchSize:   50,
	})

	tag := sanitizeDigits(time.Now().UTC().Format("150405.000"))
	sellerName := "ws_" + tag
	buyerName := "wb_" + tag
	var createdAuctionIDs []uint64
	var uploadedKeys []string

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
		var users []model.User
		if err := db.Where("username IN ?", []string{sellerName, buyerName}).Find(&users).Error; err == nil && len(users) > 0 {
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
	})

	sellerProf, _, err := authSvc.Register(ctx, service.RegisterInput{
		Username: sellerName,
		Nickname: "WorkerSeller",
		Password: "password123",
	})
	if err != nil {
		t.Fatalf("register seller: %v", err)
	}
	buyerProf, _, err := authSvc.Register(ctx, service.RegisterInput{
		Username: buyerName,
		Nickname: "WorkerBuyer",
		Password: "password123",
	})
	if err != nil {
		t.Fatalf("register buyer: %v", err)
	}
	sellerID, _ := strconv.ParseUint(sellerProf.ID, 10, 64)
	buyerID, _ := strconv.ParseUint(buyerProf.ID, 10, 64)

	// 订阅 Redis Pub/Sub 通道以验证结拍和 Outbox 补发均实时广播。
	pubsub := rdb.Subscribe(ctx, store.AuctionEventsChannel)
	t.Cleanup(func() { _ = pubsub.Close() })
	if _, err := pubsub.Receive(ctx); err != nil {
		t.Fatalf("subscribe redis channel: %v", err)
	}
	msgCh := pubsub.Channel()

	now := time.Now().UTC()

	// 1. 成交结拍测试：创建在拍拍品 -> 买家出价 15000 -> 将 end_at 调至过去 -> 执行结拍。
	soldSnap, err := auctionSvc.CreateAuction(ctx, sellerID, service.CreateAuctionInput{
		Title:        "Settle Sold Item",
		Description:  "Will be settled as SOLD",
		StartPrice:   10000,
		MinIncrement: 1000,
		EndAt:        now.Add(10 * time.Minute),
	})
	if err != nil {
		t.Fatalf("create sold auction: %v", err)
	}
	if len(soldSnap.Auction.ID) != 26 {
		t.Fatalf("expected 26-char ULID public_id, got %q", soldSnap.Auction.ID)
	}
	soldAuctionID := soldSnap.Auction.InternalID
	createdAuctionIDs = append(createdAuctionIDs, soldAuctionID)

	bidRes, err := bidSvc.PlaceBid(ctx, service.PlaceBidInput{
		AuctionID: soldAuctionID,
		BidderID:  buyerID,
		Amount:    15000,
		RequestID: "w-bid-1",
	})
	if err != nil {
		t.Fatalf("place bid: %v", err)
	}
	// 消费掉刚才出价产生的 Fast-Path Pub/Sub 消息。
	evBid := waitForPubSubEvent(t, msgCh, soldAuctionID, model.EventBidPlaced)
	if evBid.Seq != 1 {
		t.Fatalf("expected bid event seq=1, got %d", evBid.Seq)
	}

	// 将拍品结束时间回拨到 2 秒前模拟到期。
	past := now.Add(-2 * time.Second)
	if err := db.Model(&model.Auction{}).Where("id = ?", soldAuctionID).Updates(map[string]any{
		"starts_at":  past.Add(-1 * time.Hour),
		"end_at":     past,
		"max_end_at": past,
	}).Error; err != nil {
		t.Fatalf("backdate sold auction: %v", err)
	}

	settledCount, err := settleSvc.SettleDueBatch(ctx, 50)
	if err != nil || settledCount < 1 {
		t.Fatalf("expected SettleDueBatch to settle sold auction, count=%d err=%v", settledCount, err)
	}

	// 验证 AUCTION_SOLD 事件实时推送到 Redis Pub/Sub。
	evSold := waitForPubSubEvent(t, msgCh, soldAuctionID, model.EventAuctionSold)
	if evSold.Seq != 2 {
		t.Fatalf("expected sold event seq=2, got %d", evSold.Seq)
	}

	// 验证唯一成交单、买家冻结核销、卖家入账。
	var order model.Order
	if err := db.Where("auction_id = ?", soldAuctionID).First(&order).Error; err != nil {
		t.Fatalf("expected unique order for sold auction: %v", err)
	}
	if order.BuyerID != buyerID || order.SellerID != sellerID || order.FinalPrice != 15000 || strconv.FormatUint(order.WinningBidID, 10) != bidRes.Bid.ID {
		t.Fatalf("unexpected order: %+v", order)
	}

	var buyerWallet, sellerWallet model.Wallet
	db.First(&buyerWallet, buyerID)
	db.First(&sellerWallet, sellerID)
	if buyerWallet.FrozenBalance != 0 || buyerWallet.AvailableBalance != initialBalance-15000 {
		t.Fatalf("unexpected buyer wallet after settle: %+v", buyerWallet)
	}
	if sellerWallet.AvailableBalance != initialBalance+15000 {
		t.Fatalf("unexpected seller wallet after settle: %+v", sellerWallet)
	}

	// 验证已从 Redis ZSET 热榜移除。
	if _, scoreErr := rdb.ZScore(ctx, "bidflow:rank:hot_auctions", strconv.FormatUint(soldAuctionID, 10)).Result(); scoreErr == nil {
		t.Fatalf("expected settled auction to be removed from hot rank zset")
	}

	// 重复结算必须幂等安全返回 Settled=false。
	dupRes, err := settleSvc.SettleOne(ctx, soldAuctionID)
	if err != nil || dupRes.Settled {
		t.Fatalf("expected idempotent no-op on duplicate settle, got settled=%v err=%v", dupRes.Settled, err)
	}

	// 2. 流拍结拍测试：无人出价到期 -> UNSOLD 且无订单。
	unsoldSnap, err := auctionSvc.CreateAuction(ctx, sellerID, service.CreateAuctionInput{
		Title:        "Settle Unsold Item",
		Description:  "Zero bids",
		StartPrice:   10000,
		MinIncrement: 1000,
		EndAt:        now.Add(10 * time.Minute),
	})
	if err != nil {
		t.Fatalf("create unsold auction: %v", err)
	}
	unsoldID := unsoldSnap.Auction.InternalID
	createdAuctionIDs = append(createdAuctionIDs, unsoldID)

	if err := db.Model(&model.Auction{}).Where("id = ?", unsoldID).Updates(map[string]any{
		"starts_at":  past.Add(-1 * time.Hour),
		"end_at":     past,
		"max_end_at": past,
	}).Error; err != nil {
		t.Fatalf("backdate unsold auction: %v", err)
	}

	if _, err := settleSvc.SettleDueBatch(ctx, 50); err != nil {
		t.Fatalf("settle unsold batch: %v", err)
	}
	waitForPubSubEvent(t, msgCh, unsoldID, model.EventAuctionUnsold)

	var unsoldAuction model.Auction
	db.First(&unsoldAuction, unsoldID)
	if unsoldAuction.Status != model.AuctionStatusUnsold {
		t.Fatalf("expected UNSOLD status, got %s", unsoldAuction.Status)
	}
	var unsoldOrders int64
	db.Model(&model.Order{}).Where("auction_id = ?", unsoldID).Count(&unsoldOrders)
	if unsoldOrders != 0 {
		t.Fatalf("expected 0 orders for unsold auction, got %d", unsoldOrders)
	}

	// 3. Outbox 兜底补发测试：模拟 Fast-Path 失败（published_at=NULL 且早于宽限期）。
	rawFallback, _ := json.Marshal(map[string]any{"auction_id": unsoldSnap.Auction.ID, "seq": 99, "test": "outbox_replay"})
	staleEv := model.AuctionEvent{
		AuctionID: unsoldID,
		Seq:       99,
		EventType: model.EventAuctionUnsold,
		Payload:   rawFallback,
		CreatedAt: now.Add(-5 * time.Second),
	}
	if err := db.Create(&staleEv).Error; err != nil {
		t.Fatalf("insert unpublished event: %v", err)
	}

	replayed, err := runner.ReplayOutboxOnce(ctx)
	if err != nil || replayed < 1 {
		t.Fatalf("expected outbox replay >=1, got %d err=%v", replayed, err)
	}
	replayedMsg := waitForPubSubEvent(t, msgCh, unsoldID, model.EventAuctionUnsold)
	if replayedMsg.Seq != 99 {
		t.Fatalf("expected replayed seq=99, got %d", replayedMsg.Seq)
	}
	var refreshedEv model.AuctionEvent
	db.First(&refreshedEv, staleEv.ID)
	if refreshedEv.PublishedAt == nil {
		t.Fatalf("expected published_at to be populated after outbox replay")
	}

	// 4. 孤儿媒体 GC 测试：上传两张 PNG，#1 绑定头像（ATTACHED），#2 保持 PENDING；均回拨 25 小时后跑 GC。
	attachedMedia, err := mediaSvc.Upload(ctx, sellerID, model.MediaPurposeAvatar, bytes.NewReader(makeTinyPNG(t)))
	if err != nil {
		t.Fatalf("upload attached png: %v", err)
	}
	uploadedKeys = append(uploadedKeys, attachedMedia.ObjectKey)
	attachedMediaID, _ := strconv.ParseUint(attachedMedia.ID, 10, 64)
	if _, err := authSvc.UpdateProfile(ctx, sellerID, service.UpdateProfileInput{AvatarMediaID: &attachedMediaID}); err != nil {
		t.Fatalf("attach avatar media: %v", err)
	}

	orphanMedia, err := mediaSvc.Upload(ctx, sellerID, model.MediaPurposeAuctionImage, bytes.NewReader(makeTinyPNG(t)))
	if err != nil {
		t.Fatalf("upload orphan png: %v", err)
	}
	uploadedKeys = append(uploadedKeys, orphanMedia.ObjectKey)
	orphanMediaID, _ := strconv.ParseUint(orphanMedia.ID, 10, 64)

	oldTime := now.Add(-25 * time.Hour)
	db.Model(&model.MediaObject{}).Where("id IN ?", []uint64{attachedMediaID, orphanMediaID}).Update("created_at", oldTime)

	deleted, err := mediaGCSvc.RunOnce(ctx, 24*time.Hour, 50)
	if err != nil || deleted != 1 {
		t.Fatalf("expected media gc to delete exactly 1 orphan, deleted=%d err=%v", deleted, err)
	}

	// 孤儿记录在 DB 和 SeaweedFS 均已删除；已绑定记录均完好。
	var orphanCount, attachedCount int64
	db.Model(&model.MediaObject{}).Where("id = ?", orphanMediaID).Count(&orphanCount)
	db.Model(&model.MediaObject{}).Where("id = ?", attachedMediaID).Count(&attachedCount)
	if orphanCount != 0 || attachedCount != 1 {
		t.Fatalf("unexpected db counts after gc: orphan=%d attached=%d", orphanCount, attachedCount)
	}

	orphanHTTP, err := http.Get(fmt.Sprintf("%s/%s/%s", cfg.S3Endpoint, cfg.S3Bucket, orphanMedia.ObjectKey))
	if err != nil {
		t.Fatalf("check deleted orphan in s3: %v", err)
	}
	_ = orphanHTTP.Body.Close()
	if orphanHTTP.StatusCode == http.StatusOK {
		t.Fatalf("expected orphan object to be removed from seaweedfs, got 200")
	}

	attachedHTTP, err := http.Get(fmt.Sprintf("%s/%s/%s", cfg.S3Endpoint, cfg.S3Bucket, attachedMedia.ObjectKey))
	if err != nil {
		t.Fatalf("check attached object in s3: %v", err)
	}
	_ = attachedHTTP.Body.Close()
	if attachedHTTP.StatusCode != http.StatusOK {
		t.Fatalf("expected attached object to remain readable in seaweedfs, got %d", attachedHTTP.StatusCode)
	}
}

func waitForPubSubEvent(t *testing.T, ch <-chan *redis.Message, auctionID uint64, eventType model.AuctionEventType) model.PubSubEventMessage {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case raw := <-ch:
			if raw == nil {
				t.Fatalf("pubsub channel closed unexpectedly")
			}
			var msg model.PubSubEventMessage
			if err := json.Unmarshal([]byte(raw.Payload), &msg); err != nil {
				continue
			}
			if msg.AuctionID == auctionID && msg.EventType == eventType {
				return msg
			}
		case <-deadline:
			t.Fatalf("timed out waiting for pubsub event auction=%d type=%s", auctionID, eventType)
		}
	}
}

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 30, G: 144, B: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func sanitizeDigits(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			out = append(out, s[i])
		}
	}
	return string(out)
}
