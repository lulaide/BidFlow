package main

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bidflow/internal/config"
	"bidflow/internal/handler"
	"bidflow/internal/service"
	"bidflow/internal/sse"
	"bidflow/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	bootCtx, bootCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer bootCancel()

	db, err := store.OpenMySQL(bootCtx, cfg.MySQLDSN)
	if err != nil {
		logger.Error("failed to connect mysql", "error", err)
		os.Exit(1)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	rdb, err := store.OpenRedis(bootCtx, cfg.RedisAddr, cfg.RedisPass, cfg.RedisDB)
	if err != nil {
		logger.Error("failed to connect redis", "error", err)
		os.Exit(1)
	}
	defer rdb.Close()

	s3Store, err := store.NewSeaweedS3Store(bootCtx, store.S3Config{
		Endpoint:  cfg.S3Endpoint,
		Region:    cfg.S3Region,
		Bucket:    cfg.S3Bucket,
		AccessKey: cfg.S3AccessKey,
		SecretKey: cfg.S3SecretKey,
	})
	if err != nil {
		logger.Error("failed to init s3 store", "error", err)
		os.Exit(1)
	}
	if err := s3Store.EnsureBucket(bootCtx); err != nil {
		logger.Error("failed to ensure s3 bucket", "bucket", cfg.S3Bucket, "error", err)
		os.Exit(1)
	}

	userStore := store.NewUserStore(db)
	auctionStore := store.NewAuctionStore(db)
	bidStore := store.NewBidStore(db)
	walletStore := store.NewWalletStore(db)
	eventStore := store.NewEventStore(db)

	sessionStore := store.NewRedisSessionStore(rdb)
	auctionCache := store.NewAuctionCache(rdb)
	rateLimiter := store.NewHybridRateLimiter(rdb)
	eventBus := store.NewRedisEventBus(rdb, eventStore)
	sseHub := sse.NewHub(eventStore)

	subCtx, subCancel := context.WithCancel(context.Background())
	defer subCancel()
	go sseHub.RunRedisSubscriber(subCtx, rdb)

	authService := service.NewAuthService(userStore, sessionStore, cfg.SessionTTL, cfg.InitialBalanceFen)
	mediaService := service.NewMediaService(userStore, s3Store)
	auctionService := service.NewAuctionService(db, auctionStore, auctionCache)
	bidService := service.NewBidService(bidStore, auctionCache, rateLimiter, eventBus, service.BidRateConfig{
		UserLimit:       cfg.BidRateUserLimit,
		PerAuctionLimit: cfg.BidRateAuctionLimit,
		Window:          cfg.BidRateWindow,
	})
	walletService := service.NewWalletService(walletStore)

	router := handler.NewRouter(handler.RouterDeps{
		InstanceID:     cfg.InstanceID,
		AllowedOrigins: cfg.AllowedOrigins,
		SessionTTL:     cfg.SessionTTL,
		CookieSecure:   cfg.CookieSecure,
		ReadinessCheck: sqlDB.PingContext,
		Sessions:       sessionStore,
		AuthService:    authService,
		MediaService:   mediaService,
		AuctionService: auctionService,
		BidService:     bidService,
		WalletService:  walletService,
		SSEHub:         sseHub,
		EventStore:     eventStore,
	})

	srv := &nethttp.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("bidflow api starting", "instance_id", cfg.InstanceID, "addr", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-errCh:
		logger.Error("api server failed", "error", err)
		os.Exit(1)
	case <-sigCtx.Done():
		logger.Info("shutting down api server", "instance_id", cfg.InstanceID)
	}

	// 优雅停机时先停 Redis 订阅并主动断开所有长连接 SSE，避免 srv.Shutdown 卡满超时。
	subCancel()
	sseHub.CloseAll()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
	logger.Info("api server stopped", "instance_id", cfg.InstanceID)
}
