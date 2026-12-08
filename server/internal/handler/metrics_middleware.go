package handler

import (
	"strconv"
	"time"

	"bidflow/internal/metrics"
	"github.com/gin-gonic/gin"
)

// PrometheusMetrics 按匹配到的路由模板（c.FullPath）记录 HTTP RED 指标，防止具体 URL 参数引发高基数爆炸。
func PrometheusMetrics() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		// 跳过 /metrics 自身抓取，避免监控拉取污染业务指标。
		if route == "/metrics" {
			return
		}

		status := strconv.Itoa(c.Writer.Status())
		metrics.HTTPRequestsTotal.WithLabelValues(c.Request.Method, route, status).Inc()
		metrics.HTTPRequestDuration.WithLabelValues(c.Request.Method, route).Observe(time.Since(start).Seconds())
	}
}
