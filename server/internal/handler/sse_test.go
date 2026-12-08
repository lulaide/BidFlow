package handler_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"bidflow/internal/config"
	"bidflow/internal/handler"
	"bidflow/internal/model"
	"bidflow/internal/service"
	"bidflow/internal/sse"
	"bidflow/internal/store"
	"github.com/gin-gonic/gin"
)

type parsedSSEEvent struct {
	ID    string
	Event string
	Data  string
}

func TestDualInstanceSSERealtimeAndReplay(t *testing.T) {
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

	userStore := store.NewUserStore(db)
	auctionStore := store.NewAuctionStore(db)
	bidStore := store.NewBidStore(db)
	eventStore := store.NewEventStore(db)

	sessionStore := store.NewRedisSessionStore(rdb)
	auctionCache := store.NewAuctionCache(rdb)
	eventBus := store.NewRedisEventBus(rdb, eventStore)

	authSvc := service.NewAuthService(userStore, sessionStore, time.Hour, 1_000_000)
	auctionSvc := service.NewAuctionService(db, auctionStore, auctionCache)
	bidSvc := service.NewBidService(bidStore, auctionCache, nil, eventBus, service.BidRateConfig{})

	// 创建两个独立 API 实例（各自独立的 sse.Hub，共享同一个 Redis Pub/Sub）。
	hubA := sse.NewHub(eventStore)
	hubB := sse.NewHub(eventStore)
	subCtx, subCancel := context.WithCancel(ctx)
	t.Cleanup(func() {
		subCancel()
		hubA.CloseAll()
		hubB.CloseAll()
	})
	go hubA.RunRedisSubscriber(subCtx, rdb)
	go hubB.RunRedisSubscriber(subCtx, rdb)
	time.Sleep(150 * time.Millisecond)

	routerA := handler.NewRouter(handler.RouterDeps{
		InstanceID:     "api-a",
		AllowedOrigins: []string{"http://localhost:8080"},
		SessionTTL:     time.Hour,
		Sessions:       sessionStore,
		AuthService:    authSvc,
		AuctionService: auctionSvc,
		BidService:     bidSvc,
		SSEHub:         hubA,
		EventStore:     eventStore,
	})
	routerB := handler.NewRouter(handler.RouterDeps{
		InstanceID:     "api-b",
		AllowedOrigins: []string{"http://localhost:8080"},
		SessionTTL:     time.Hour,
		Sessions:       sessionStore,
		AuthService:    authSvc,
		AuctionService: auctionSvc,
		BidService:     bidSvc,
		SSEHub:         hubB,
		EventStore:     eventStore,
	})

	srvA := httptest.NewServer(routerA)
	srvB := httptest.NewServer(routerB)
	t.Cleanup(func() {
		hubA.CloseAll()
		hubB.CloseAll()
		srvA.Close()
		srvB.Close()
	})

	tag := sanitizeSuffix(time.Now().UTC().Format("150405.000"))
	sellerName := "sses_" + tag
	buyerName := "sseb_" + tag
	var createdAuctionID uint64

	t.Cleanup(func() {
		if createdAuctionID > 0 {
			_ = auctionCache.InvalidateDetail(context.Background(), createdAuctionID)
			_ = auctionCache.RemoveFromHotRank(context.Background(), createdAuctionID)
			_ = db.Where("auction_id = ?", createdAuctionID).Delete(&model.AuctionEvent{}).Error
			_ = db.Where("auction_id = ?", createdAuctionID).Delete(&model.WalletHold{}).Error
			_ = db.Where("auction_id = ?", createdAuctionID).Delete(&model.Bid{}).Error
			_ = db.Where("id = ?", createdAuctionID).Delete(&model.Auction{}).Error
		}
		var users []model.User
		if err := db.Where("username IN ?", []string{sellerName, buyerName}).Find(&users).Error; err == nil && len(users) > 0 {
			ids := make([]uint64, 0, len(users))
			for _, u := range users {
				ids = append(ids, u.ID)
			}
			_ = db.Where("user_id IN ?", ids).Delete(&model.WalletLedger{}).Error
			_ = db.Where("user_id IN ?", ids).Delete(&model.Wallet{}).Error
			_ = db.Where("id IN ?", ids).Delete(&model.User{}).Error
		}
	})

	sellerProf, _, err := authSvc.Register(ctx, service.RegisterInput{Username: sellerName, Nickname: "SSESeller", Password: "password123"})
	if err != nil {
		t.Fatalf("register seller: %v", err)
	}
	buyerProf, _, err := authSvc.Register(ctx, service.RegisterInput{Username: buyerName, Nickname: "SSEBuyer", Password: "password123"})
	if err != nil {
		t.Fatalf("register buyer: %v", err)
	}
	sellerID, _ := strconv.ParseUint(sellerProf.ID, 10, 64)
	buyerID, _ := strconv.ParseUint(buyerProf.ID, 10, 64)

	snap, err := auctionSvc.CreateAuction(ctx, sellerID, service.CreateAuctionInput{
		Title:        "Dual-Instance SSE Item",
		Description:  "Cross-instance realtime push test",
		StartPrice:   10000,
		MinIncrement: 1000,
		EndAt:        time.Now().UTC().Add(20 * time.Minute),
	})
	if err != nil {
		t.Fatalf("create auction: %v", err)
	}
	if len(snap.Auction.ID) != 26 {
		t.Fatalf("expected 26-char ULID public_id, got %q", snap.Auction.ID)
	}
	createdAuctionID = snap.Auction.InternalID

	// 1. 客户端直连 API B 订阅 SSE 流；在 API A 提交出价 -> API B 必须实时推给客户端。
	sseCtx, sseCancel := context.WithTimeout(ctx, 5*time.Second)
	defer sseCancel()
	req, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, srvB.URL+"/api/auctions/"+snap.Auction.ID+"/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("connect api-b sse: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream content-type, got %q", ct)
	}

	evCh := make(chan parsedSSEEvent, 4)
	go readSSEEvents(resp, evCh)

	// 等待初始注释帧和订阅登记完成后，在 API A 侧出价。
	time.Sleep(100 * time.Millisecond)
	if _, err := bidSvc.PlaceBid(ctx, service.PlaceBidInput{
		AuctionID: createdAuctionID,
		BidderID:  buyerID,
		Amount:    10000,
		RequestID: "sse-bid-1",
	}); err != nil {
		t.Fatalf("place bid 1 on api-a: %v", err)
	}

	select {
	case ev := <-evCh:
		if ev.ID != "1" || ev.Event != "BID_PLACED" {
			t.Fatalf("expected id=1 event=BID_PLACED on api-b, got %+v", ev)
		}
		var payload model.BidPlacedEventPayload
		if err := json.Unmarshal([]byte(ev.Data), &payload); err != nil || payload.CurrentPrice != 10000 {
			t.Fatalf("unexpected sse payload: %s (%v)", ev.Data, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for cross-instance SSE BID_PLACED on api-b")
	}
	sseCancel()

	// 2. 断线重放测试：断开期间在 API A 发生第 2 笔出价 -> 带 Last-Event-ID: 1 重连 API B 必须自动补发 id=2。
	if _, err := bidSvc.PlaceBid(ctx, service.PlaceBidInput{
		AuctionID: createdAuctionID,
		BidderID:  buyerID,
		Amount:    12000,
		RequestID: "sse-bid-2",
	}); err != nil {
		t.Fatalf("place bid 2 while client offline: %v", err)
	}

	replayCtx, replayCancel := context.WithTimeout(ctx, 5*time.Second)
	defer replayCancel()
	replayReq, _ := http.NewRequestWithContext(replayCtx, http.MethodGet, srvB.URL+"/api/auctions/"+snap.Auction.ID+"/events", nil)
	replayReq.Header.Set("Last-Event-ID", "1")
	replayResp, err := http.DefaultClient.Do(replayReq)
	if err != nil {
		t.Fatalf("connect api-b sse with Last-Event-ID: %v", err)
	}
	defer replayResp.Body.Close()

	replayCh := make(chan parsedSSEEvent, 4)
	go readSSEEvents(replayResp, replayCh)

	select {
	case ev := <-replayCh:
		if ev.ID != "2" || ev.Event != "BID_PLACED" {
			t.Fatalf("expected replayed id=2 event=BID_PLACED, got %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for Last-Event-ID replay on api-b")
	}
}

func TestSSESlowConsumerEviction(t *testing.T) {
	hub := sse.NewHubWithBuffer(nil, 2)
	sub := hub.Subscribe(42)

	// 写入 2 条填满容量为 2 的有界队列，第 3 条应触发慢消费者保护并主动关闭通道。
	for seq := uint64(1); seq <= 3; seq++ {
		hub.Dispatch(context.Background(), model.PubSubEventMessage{
			AuctionID: 42,
			Seq:       seq,
			EventType: model.EventBidPlaced,
			Payload:   json.RawMessage(`{"seq":` + strconv.FormatUint(seq, 10) + `}`),
		})
	}

	// 排空缓冲里的 2 条后，通道必须已关闭。
	<-sub.C()
	<-sub.C()
	if _, open := <-sub.C(); open {
		t.Fatalf("expected slow consumer channel to be closed after bounded buffer overflow")
	}
}

func readSSEEvents(resp *http.Response, out chan<- parsedSSEEvent) {
	scanner := bufio.NewScanner(resp.Body)
	var cur parsedSSEEvent
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if cur.Event != "" || cur.Data != "" {
				out <- cur
				cur = parsedSSEEvent{}
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if v, ok := strings.CutPrefix(line, "id:"); ok {
			cur.ID = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "event:"); ok {
			cur.Event = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "data:"); ok {
			cur.Data = strings.TrimSpace(v)
		}
	}
}
