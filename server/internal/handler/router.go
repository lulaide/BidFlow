package handler

import (
	"context"
	"net/http"
	"time"

	"bidflow/internal/service"
	"bidflow/internal/sse"
	"bidflow/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type RouterDeps struct {
	InstanceID     string
	AllowedOrigins []string
	SessionTTL     time.Duration
	CookieSecure   bool
	ReadinessCheck func(context.Context) error
	Sessions       store.SessionStore
	AuthService    *service.AuthService
	MediaService   *service.MediaService
	AuctionService *service.AuctionService
	BidService     *service.BidService
	WalletService  *service.WalletService
	SSEHub         *sse.Hub
	EventStore     *store.EventStore
}

func NewRouter(deps RouterDeps) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(RequestLogger())
	r.Use(PrometheusMetrics())
	r.Use(OriginCheck(deps.AllowedOrigins))
	if deps.Sessions != nil {
		r.Use(OptionalAuth(deps.Sessions))
	}

	// Liveness 存活探针：只反映进程存活，不查外部依赖，防止 DB/Redis 抖动导致误杀重启。
	healthHandler := func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":      "ok",
			"instance_id": deps.InstanceID,
			"server_now":  time.Now().UTC().Format(time.RFC3339Nano),
		})
	}
	r.GET("/healthz", healthHandler)

	// Readiness 就绪探针：校验核心 MySQL 连通性，用于流量摘除与启动就绪判断。
	r.GET("/readyz", func(c *gin.Context) {
		if deps.ReadinessCheck != nil {
			checkCtx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := deps.ReadinessCheck(checkCtx); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{
					"status":      "not_ready",
					"instance_id": deps.InstanceID,
					"error":       err.Error(),
				})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"status":      "ready",
			"instance_id": deps.InstanceID,
		})
	})

	// Prometheus 指标采集端点。
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	authHandler := NewAuthHandler(deps.AuthService, deps.SessionTTL, deps.CookieSecure)
	mediaHandler := NewMediaHandler(deps.MediaService)
	auctionHandler := NewAuctionHandler(deps.AuctionService, deps.BidService)
	walletHandler := NewWalletHandler(deps.WalletService)

	api := r.Group("/api")
	{
		api.GET("/health", healthHandler)

		auth := api.Group("/auth")
		{
			auth.POST("/register", authHandler.Register)
			auth.POST("/login", authHandler.Login)
			auth.POST("/logout", authHandler.Logout)
			auth.GET("/me", RequireAuth(), authHandler.Me)
		}

		// 公开拍品浏览接口（允许访客访问，Redis 会话故障时自动降级为访客态）。
		if deps.AuctionService != nil {
			api.GET("/auctions", auctionHandler.List)
			api.GET("/auctions/hot", auctionHandler.Hot)
			api.GET("/auctions/:id", auctionHandler.Detail)
			api.GET("/auctions/:id/curve", auctionHandler.PriceCurve)
		}
		if deps.SSEHub != nil && deps.AuctionService != nil {
			sseHandler := NewSSEHandler(deps.InstanceID, deps.SSEHub, deps.EventStore, deps.AuctionService)
			api.GET("/auctions/:id/events", sseHandler.Stream)
		}

		protected := api.Group("", RequireAuth())
		{
			protected.PATCH("/profile", authHandler.UpdateProfile)
			protected.POST("/media/upload", mediaHandler.Upload)

			if deps.AuctionService != nil {
				protected.POST("/auctions", auctionHandler.Create)
				protected.GET("/me/auctions", auctionHandler.MyAuctions)
				protected.GET("/me/bids", auctionHandler.MyBids)
				protected.GET("/me/orders", auctionHandler.MyOrders)
			}
			if deps.BidService != nil {
				protected.POST("/auctions/:id/bids", auctionHandler.PlaceBid)
			}
			if deps.WalletService != nil {
				protected.GET("/wallet", walletHandler.Overview)
				protected.POST("/wallet/topup", walletHandler.TopUp)
			}
		}
	}

	return r
}
