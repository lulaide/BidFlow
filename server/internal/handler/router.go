package handler

import (
	"net/http"
	"time"

	"bidflow/internal/service"
	"bidflow/internal/store"
	"github.com/gin-gonic/gin"
)

type RouterDeps struct {
	InstanceID     string
	AllowedOrigins []string
	SessionTTL     time.Duration
	CookieSecure   bool
	Sessions       store.SessionStore
	AuthService    *service.AuthService
	MediaService   *service.MediaService
}

func NewRouter(deps RouterDeps) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(RequestLogger())
	r.Use(OriginCheck(deps.AllowedOrigins))
	if deps.Sessions != nil {
		r.Use(OptionalAuth(deps.Sessions))
	}

	healthHandler := func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":      "ok",
			"instance_id": deps.InstanceID,
			"server_now":  time.Now().UTC().Format(time.RFC3339Nano),
		})
	}
	r.GET("/healthz", healthHandler)

	authHandler := NewAuthHandler(deps.AuthService, deps.SessionTTL, deps.CookieSecure)
	mediaHandler := NewMediaHandler(deps.MediaService)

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

		protected := api.Group("", RequireAuth())
		{
			protected.PATCH("/profile", authHandler.UpdateProfile)
			protected.POST("/media/upload", mediaHandler.Upload)
		}
	}

	return r
}
