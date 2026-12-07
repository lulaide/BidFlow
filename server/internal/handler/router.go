package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type RouterDeps struct {
	InstanceID string
}

func NewRouter(deps RouterDeps) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":      "ok",
			"instance_id": deps.InstanceID,
			"server_now":  time.Now().UTC().Format(time.RFC3339Nano),
		})
	})

	api := r.Group("/api")
	{
		api.GET("/health", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"status":      "ok",
				"instance_id": deps.InstanceID,
				"server_now":  time.Now().UTC().Format(time.RFC3339Nano),
			})
		})
	}

	return r
}
