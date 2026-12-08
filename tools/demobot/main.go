package main

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type botConfig struct {
	TargetURL       string
	Origin          string
	MinLiveAuctions int
	BidInterval     time.Duration
	RefillInterval  time.Duration
}

type botAccount struct {
	Username string
	Nickname string
	Password string
	PublicID string
	Client   *http.Client
}

type catalogItem struct {
	Title        string
	Description  string
	StartPrice   int64
	MinIncrement int64
	Palette      [2]color.RGBA
}

var demoCatalog = []catalogItem{
	{
		Title:        "Leica M6 Classic 复古胶片相机（成色 98 新）",
		Description:  "经典全机械旁轴，测光精准、快门清脆，附原厂背带与镜头盖。",
		StartPrice:   120000,
		MinIncrement: 5000,
		Palette:      [2]color.RGBA{{R: 30, G: 41, B: 59, A: 255}, {R: 246, G: 130, B: 31, A: 255}},
	},
	{
		Title:        "HHKB Professional Hybrid Type-S 雪白静音键盘",
		Description:  "静电容蓝牙双模，原厂无刻键帽套装，极客编程收藏级手感。",
		StartPrice:   80000,
		MinIncrement: 3000,
		Palette:      [2]color.RGBA{{R: 15, G: 23, B: 42, A: 255}, {R: 56, G: 189, B: 248, A: 255}},
	},
	{
		Title:        "NVIDIA RTX 4090 Founders Edition 典藏公版卡",
		Description:  "原装未拆封公版散热美学，本地推理与图形工作站神器。",
		StartPrice:   450000,
		MinIncrement: 10000,
		Palette:      [2]color.RGBA{{R: 16, G: 185, B: 129, A: 255}, {R: 17, G: 24, B: 39, A: 255}},
	},
	{
		Title:        "Sony WH-1000XM5 午夜蓝限量降噪耳机",
		Description:  "双芯八麦主动降噪，附硬质收纳盒，几乎全新。",
		StartPrice:   60000,
		MinIncrement: 2000,
		Palette:      [2]color.RGBA{{R: 37, G: 99, B: 235, A: 255}, {R: 124, G: 58, B: 237, A: 255}},
	},
	{
		Title:        "Grand Seiko 雪花盘 SBGA211 Spring Drive 腕表",
		Description:  "钛金属表壳与扫秒机芯，信州雪景手工表盘纹理。",
		StartPrice:   320000,
		MinIncrement: 10000,
		Palette:      [2]color.RGBA{{R: 51, G: 65, B: 85, A: 255}, {R: 148, G: 163, B: 184, A: 255}},
	},
	{
		Title:        "Teenage Engineering OP-1 Field 便携合成器",
		Description:  "阳极氧化铝机身，支持 32-bit 音频采样与四轨磁带编曲。",
		StartPrice:   260000,
		MinIncrement: 8000,
		Palette:      [2]color.RGBA{{R: 236, G: 72, B: 153, A: 255}, {R: 249, G: 115, B: 22, A: 255}},
	},
	{
		Title:        "Mac Studio M2 Ultra 128GB 统一内存主机",
		Description:  "静音桌面工作站，轻松运行本地大模型与多容器集群。",
		StartPrice:   380000,
		MinIncrement: 10000,
		Palette:      [2]color.RGBA{{R: 99, G: 102, B: 241, A: 255}, {R: 6, G: 182, B: 212, A: 255}},
	},
	{
		Title:        "Analog Pocket 透明限量掌机 + 底座套装",
		Description:  "FPGA 硬件级像素还原，3.5 英寸 1600x1440 视网膜屏。",
		StartPrice:   95000,
		MinIncrement: 4000,
		Palette:      [2]color.RGBA{{R: 139, G: 92, B: 246, A: 255}, {R: 236, G: 72, B: 153, A: 255}},
	},
	{
		Title:        "Herman Miller Embody 人体工学椅（同步黑）",
		Description:  "像素矩阵动态椅背支撑，久坐编程护腰旗舰款。",
		StartPrice:   180000,
		MinIncrement: 5000,
		Palette:      [2]color.RGBA{{R: 20, G: 184, B: 166, A: 255}, {R: 15, G: 23, B: 42, A: 255}},
	},
	{
		Title:        "Fujifilm X100VI 银黑复古便携微单",
		Description:  "4000 万像素五轴防抖，内置 20 种经典胶片模拟。",
		StartPrice:   210000,
		MinIncrement: 6000,
		Palette:      [2]color.RGBA{{R: 245, G: 158, B: 11, A: 255}, {R: 220, G: 38, B: 38, A: 255}},
	},
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := loadConfig()
	logger.Info("bidflow demo bot simulator starting",
		"target_url", cfg.TargetURL,
		"min_live_auctions", cfg.MinLiveAuctions,
		"bid_interval", cfg.BidInterval.String(),
	)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	waitForReady(ctx, cfg.TargetURL)
	if ctx.Err() != nil {
		return
	}

	seller := newBot("demo_curator", "BidFlow 甄选官", "DemoBotPass123!")
	buyers := []*botAccount{
		newBot("bot_pixel", "PixelHunter", "DemoBotPass123!"),
		newBot("bot_leica", "胶片收藏家", "DemoBotPass123!"),
		newBot("bot_alpha", "AlphaBidder", "DemoBotPass123!"),
		newBot("bot_owl", "熬夜捡漏王", "DemoBotPass123!"),
		newBot("bot_turbo", "闪电加价手", "DemoBotPass123!"),
		newBot("bot_zen", "佛系竞拍客", "DemoBotPass123!"),
	}

	if err := ensureLoggedIn(ctx, cfg, seller); err != nil {
		logger.Error("seller bot auth failed", "error", err)
		os.Exit(1)
	}
	for _, b := range buyers {
		if err := ensureLoggedIn(ctx, cfg, b); err != nil {
			logger.Error("buyer bot auth failed", "user", b.Username, "error", err)
			os.Exit(1)
		}
		_ = ensureBalance(ctx, cfg, b, 2_000_000)
	}

	// 启动后立即检查并补足演示拍品。
	refillAuctions(ctx, cfg, seller)

	bidTicker := time.NewTicker(cfg.BidInterval)
	refillTicker := time.NewTicker(cfg.RefillInterval)
	defer bidTicker.Stop()
	defer refillTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			logger.Info("bidflow demo bot simulator stopped")
			return
		case <-refillTicker.C:
			refillAuctions(ctx, cfg, seller)
		case <-bidTicker.C:
			simulateOneBid(ctx, cfg, buyers)
		}
	}
}

func loadConfig() botConfig {
	target := strings.TrimRight(envStr("TARGET_URL", "http://localhost:8080"), "/")
	origin := strings.TrimRight(envStr("ORIGIN", target), "/")
	minLive := envInt("MIN_LIVE_AUCTIONS", 5)
	bidMs := envInt("BID_INTERVAL_MS", 2500)
	refillSec := envInt("REFILL_INTERVAL_SEC", 15)
	return botConfig{
		TargetURL:       target,
		Origin:          origin,
		MinLiveAuctions: max(minLive, 2),
		BidInterval:     time.Duration(max(bidMs, 500)) * time.Millisecond,
		RefillInterval:  time.Duration(max(refillSec, 5)) * time.Second,
	}
}

func newBot(username, nickname, password string) *botAccount {
	jar, _ := cookiejar.New(nil)
	return &botAccount{
		Username: username,
		Nickname: nickname,
		Password: password,
		Client: &http.Client{
			Jar:     jar,
			Timeout: 10 * time.Second,
		},
	}
}

func waitForReady(ctx context.Context, targetURL string) {
	client := &http.Client{Timeout: 3 * time.Second}
	for ctx.Err() == nil {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+"/api/health", nil)
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		slog.Info("waiting for bidflow api to become healthy", "target_url", targetURL)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func ensureLoggedIn(ctx context.Context, cfg botConfig, bot *botAccount) error {
	// 先尝试登录；若账号不存在再注册。
	var envelope struct {
		User struct {
			PublicID string `json:"public_id"`
		} `json:"user"`
	}
	status, err := doJSON(ctx, cfg, bot.Client, http.MethodPost, "/api/auth/login", map[string]any{
		"username": bot.Username,
		"password": bot.Password,
	}, &envelope)
	if err == nil && status == http.StatusOK {
		bot.PublicID = envelope.User.PublicID
		return nil
	}

	status, err = doJSON(ctx, cfg, bot.Client, http.MethodPost, "/api/auth/register", map[string]any{
		"username": bot.Username,
		"nickname": bot.Nickname,
		"password": bot.Password,
	}, &envelope)
	if err != nil || (status != http.StatusCreated && status != http.StatusOK) {
		return fmt.Errorf("register %s failed (status=%d, err=%v)", bot.Username, status, err)
	}
	bot.PublicID = envelope.User.PublicID
	return nil
}

func ensureBalance(ctx context.Context, cfg botConfig, bot *botAccount, minBalance int64) error {
	var wallet struct {
		AvailableBalance int64 `json:"available_balance"`
	}
	status, err := doJSON(ctx, cfg, bot.Client, http.MethodGet, "/api/wallet", nil, &wallet)
	if err != nil || status != http.StatusOK {
		return err
	}
	if wallet.AvailableBalance >= minBalance {
		return nil
	}
	_, err = doJSON(ctx, cfg, bot.Client, http.MethodPost, "/api/wallet/topup", map[string]any{
		"amount": 5_000_000,
	}, nil)
	return err
}

type auctionListResp struct {
	Items []struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		StartPrice   int64  `json:"start_price"`
		MinIncrement int64  `json:"min_increment"`
		CurrentPrice int64  `json:"current_price"`
		NextMinBid   int64  `json:"next_min_bid"`
		BidCount     uint64 `json:"bid_count"`
		Leader       *struct {
			PublicID string `json:"public_id"`
		} `json:"leader"`
	} `json:"items"`
}

func refillAuctions(ctx context.Context, cfg botConfig, seller *botAccount) {
	var liveResp auctionListResp
	status, err := doJSON(ctx, cfg, seller.Client, http.MethodGet, "/api/auctions?status=LIVE&page_size=20", nil, &liveResp)
	if err != nil || status != http.StatusOK {
		slog.Warn("failed to check live auctions", "status", status, "error", err)
		return
	}

	activeTitles := make(map[string]struct{}, len(liveResp.Items))
	for _, a := range liveResp.Items {
		activeTitles[a.Title] = struct{}{}
	}

	needLive := cfg.MinLiveAuctions - len(liveResp.Items)
	for i := 0; i < needLive; i++ {
		item := pickDistinctCatalogItem(activeTitles)
		activeTitles[item.Title] = struct{}{}
		duration := time.Duration(180+rand.IntN(240)) * time.Second // 3~7 分钟快节奏演示
		createDemoAuction(ctx, cfg, seller, item, nil, time.Now().UTC().Add(duration))
	}

	// 同时保活至少 1 场定时开拍（UPCOMING）拍品，展示定时开拍倒计时效果。
	var upcomingResp auctionListResp
	if status, err := doJSON(ctx, cfg, seller.Client, http.MethodGet, "/api/auctions?status=UPCOMING&page_size=5", nil, &upcomingResp); err == nil && status == http.StatusOK {
		if len(upcomingResp.Items) == 0 {
			item := pickDistinctCatalogItem(activeTitles)
			startsAt := time.Now().UTC().Add(90 * time.Second)
			createDemoAuction(ctx, cfg, seller, item, &startsAt, startsAt.Add(5*time.Minute))
		}
	}
}

func pickDistinctCatalogItem(used map[string]struct{}) catalogItem {
	candidates := make([]catalogItem, 0, len(demoCatalog))
	for _, item := range demoCatalog {
		if _, exists := used[item.Title]; !exists {
			candidates = append(candidates, item)
		}
	}
	if len(candidates) > 0 {
		return candidates[rand.IntN(len(candidates))]
	}
	return demoCatalog[rand.IntN(len(demoCatalog))]
}

func createDemoAuction(ctx context.Context, cfg botConfig, seller *botAccount, item catalogItem, startsAt *time.Time, endAt time.Time) {
	coverID := uploadCoverPNG(ctx, cfg, seller.Client, item.Palette)
	body := map[string]any{
		"title":              item.Title,
		"description":        item.Description,
		"start_price":        item.StartPrice,
		"min_increment":      item.MinIncrement,
		"end_at":             endAt.UTC().Format(time.RFC3339),
		"enable_anti_snipe":  true,
		"max_extend_seconds": 180,
	}
	if coverID != "" {
		body["cover_media_id"] = coverID
	}
	if startsAt != nil {
		body["starts_at"] = startsAt.UTC().Format(time.RFC3339)
	}

	status, err := doJSON(ctx, cfg, seller.Client, http.MethodPost, "/api/auctions", body, nil)
	if err == nil && status == http.StatusUnauthorized {
		// 会话失效（例如 Redis 重启或过期）时自动重新登录并重试一次。
		if loginErr := ensureLoggedIn(ctx, cfg, seller); loginErr == nil {
			coverID = uploadCoverPNG(ctx, cfg, seller.Client, item.Palette)
			if coverID != "" {
				body["cover_media_id"] = coverID
			}
			status, err = doJSON(ctx, cfg, seller.Client, http.MethodPost, "/api/auctions", body, nil)
		}
	}
	if err != nil || status != http.StatusCreated {
		slog.Warn("failed to create demo auction", "title", item.Title, "status", status, "error", err)
		return
	}
	slog.Info("demo seller published auction", "title", item.Title, "scheduled", startsAt != nil)
}

func simulateOneBid(ctx context.Context, cfg botConfig, buyers []*botAccount) {
	if len(buyers) == 0 {
		return
	}
	var liveResp auctionListResp
	status, err := doJSON(ctx, cfg, buyers[0].Client, http.MethodGet, "/api/auctions?status=LIVE&page_size=20", nil, &liveResp)
	if err != nil || status != http.StatusOK || len(liveResp.Items) == 0 {
		return
	}

	// 随机挑选一个在拍场次（稍微偏向已有出价的场次制造热榜拉锯感）。
	auction := liveResp.Items[rand.IntN(len(liveResp.Items))]

	// 挑选一位非当前领先者的买家机器人。
	candidates := make([]*botAccount, 0, len(buyers))
	for _, b := range buyers {
		if auction.Leader == nil || auction.Leader.PublicID != b.PublicID {
			candidates = append(candidates, b)
		}
	}
	if len(candidates) == 0 {
		return
	}
	bidder := candidates[rand.IntN(len(candidates))]

	// 70% 按最低加价，20% 加 2 倍幅度，10% 加 3 倍幅度。
	mult := int64(1)
	if r := rand.IntN(10); r >= 9 {
		mult = 3
	} else if r >= 7 {
		mult = 2
	}
	amount := auction.NextMinBid
	if auction.BidCount > 0 && mult > 1 {
		amount = auction.CurrentPrice + mult*auction.MinIncrement
	}

	reqID := randomHex(12)
	status, err = doJSON(ctx, cfg, bidder.Client, http.MethodPost, "/api/auctions/"+auction.ID+"/bids", map[string]any{
		"amount":     amount,
		"request_id": reqID,
	}, nil)
	if err != nil {
		return
	}
	if status == http.StatusUnauthorized {
		// 会话失效时自动重登并补齐余额，然后重放本次出价。
		if loginErr := ensureLoggedIn(ctx, cfg, bidder); loginErr != nil {
			slog.Warn("demo bot re-login failed", "bot", bidder.Username, "error", loginErr)
			return
		}
		_ = ensureBalance(ctx, cfg, bidder, 2_000_000)
		status, err = doJSON(ctx, cfg, bidder.Client, http.MethodPost, "/api/auctions/"+auction.ID+"/bids", map[string]any{
			"amount":     amount,
			"request_id": reqID,
		}, nil)
		if err != nil {
			return
		}
	}
	if status == http.StatusConflict {
		// 若余额不足，自动演示充值供下一轮使用。
		_ = ensureBalance(ctx, cfg, bidder, 2_000_000)
		return
	}
	if status == http.StatusCreated {
		slog.Info("demo bot placed bid",
			"bot", bidder.Nickname,
			"auction_id", auction.ID,
			"amount_fen", amount,
		)
	}
}

func uploadCoverPNG(ctx context.Context, cfg botConfig, client *http.Client, palette [2]color.RGBA) string {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			t := (float64(x)/640.0 + float64(y)/360.0) / 2.0
			r := uint8(float64(palette[0].R)*(1-t) + float64(palette[1].R)*t)
			g := uint8(float64(palette[0].G)*(1-t) + float64(palette[1].G)*t)
			b := uint8(float64(palette[0].B)*(1-t) + float64(palette[1].B)*t)
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return ""
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("purpose", "AUCTION_IMAGE")
	fw, err := mw.CreateFormFile("file", "demo-cover.png")
	if err != nil {
		return ""
	}
	_, _ = fw.Write(pngBuf.Bytes())
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TargetURL+"/api/media/upload", &body)
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", cfg.Origin)

	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return ""
	}
	var res struct {
		Media struct {
			ID string `json:"id"`
		} `json:"media"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return ""
	}
	return res.Media.ID
}

func doJSON(ctx context.Context, cfg botConfig, client *http.Client, method, path string, body any, dst any) (int, error) {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, cfg.TargetURL+path, r)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", cfg.Origin)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(resp.Body)
	if dst != nil && len(rawResp) > 0 && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_ = json.Unmarshal(rawResp, dst)
	}
	return resp.StatusCode, nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = cryptorand.Read(buf)
	return hex.EncodeToString(buf)
}

func envStr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}
