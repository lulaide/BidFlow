package handler

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"bidflow/internal/store"
	"github.com/gin-gonic/gin"
)

const (
	SessionCookieName     = "bidflow_session"
	ctxKeyRequestID       = "request_id"
	ctxKeyUserID          = "user_id"
	ctxKeySessionToken    = "session_token"
	ctxKeySessionDegraded = "session_degraded"
)

func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		reqID := c.GetHeader("X-Request-ID")
		if reqID == "" {
			var buf [8]byte
			_, _ = rand.Read(buf[:])
			reqID = hex.EncodeToString(buf[:])
		}
		c.Set(ctxKeyRequestID, reqID)
		c.Header("X-Request-ID", reqID)

		c.Next()

		slog.Info("http request",
			"request_id", reqID,
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"latency_ms", time.Since(start).Milliseconds(),
		)
	}
}

// OriginCheck defends state-changing endpoints against CSRF by validating Origin/Referer.
func OriginCheck(allowedOrigins []string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[strings.TrimRight(strings.ToLower(origin), "/")] = struct{}{}
	}

	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}

		// Explicit cross-site fetch metadata header from modern browsers is always rejected.
		if fetchSite := strings.ToLower(c.GetHeader("Sec-Fetch-Site")); fetchSite == "cross-site" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": ErrorBody{Code: "CSRF_REJECTED", Message: "cross-site request rejected"},
			})
			return
		}

		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin == "" {
			if ref := strings.TrimSpace(c.GetHeader("Referer")); ref != "" {
				if u, err := url.Parse(ref); err == nil && u.Scheme != "" && u.Host != "" {
					origin = u.Scheme + "://" + u.Host
				}
			}
		}

		if origin != "" {
			normalized := strings.TrimRight(strings.ToLower(origin), "/")
			_, inAllowList := allowed[normalized]
			sameHost := strings.EqualFold(normalized, "http://"+c.Request.Host) ||
				strings.EqualFold(normalized, "https://"+c.Request.Host)
			if !inAllowList && !sameHost {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
					"error": ErrorBody{Code: "CSRF_REJECTED", Message: "origin not allowed"},
				})
				return
			}
		}

		c.Next()
	}
}

// OptionalAuth resolves the Redis session cookie if present.
// When Redis fails, public routes continue as guest while protected routes return 503.
func OptionalAuth(sessions store.SessionStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(SessionCookieName)
		if err != nil || token == "" {
			c.Next()
			return
		}
		c.Set(ctxKeySessionToken, token)

		userID, found, err := sessions.GetSession(c.Request.Context(), token)
		if err != nil {
			slog.Warn("redis session lookup degraded",
				"request_id", c.GetString(ctxKeyRequestID),
				"error", err,
			)
			c.Set(ctxKeySessionDegraded, true)
			c.Next()
			return
		}
		if found {
			c.Set(ctxKeyUserID, userID)
		}
		c.Next()
	}
}

func RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetBool(ctxKeySessionDegraded) {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": ErrorBody{Code: "SERVICE_UNAVAILABLE", Message: "session service temporarily unavailable"},
			})
			return
		}
		if currentUserID(c) == 0 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": ErrorBody{Code: "UNAUTHORIZED", Message: "authentication required"},
			})
			return
		}
		c.Next()
	}
}

func currentUserID(c *gin.Context) uint64 {
	v, ok := c.Get(ctxKeyUserID)
	if !ok {
		return 0
	}
	id, _ := v.(uint64)
	return id
}
