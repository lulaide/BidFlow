package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	InstanceID string
	HTTPAddr   string

	MySQLDSN  string
	RedisAddr string
	RedisPass string
	RedisDB   int

	S3Endpoint  string
	S3Bucket    string
	S3AccessKey string
	S3SecretKey string
	S3Region    string

	WorkerMetricsAddr   string
	SessionTTL          time.Duration
	CookieSecure        bool
	AllowedOrigins      []string
	InitialBalanceFen   int64
	BidRateUserLimit    int
	BidRateAuctionLimit int
	BidRateWindow       time.Duration
}

func Load() (Config, error) {
	redisDB, err := envInt("REDIS_DB", 0)
	if err != nil {
		return Config{}, err
	}
	sessionTTL, err := envDuration("SESSION_TTL", 24*time.Hour)
	if err != nil {
		return Config{}, err
	}
	cookieSecure, err := envBool("COOKIE_SECURE", false)
	if err != nil {
		return Config{}, err
	}
	initialBalance, err := envInt64("INITIAL_BALANCE_FEN", 1000000)
	if err != nil {
		return Config{}, err
	}
	bidRateUserLimit, err := envInt("BID_RATE_USER_LIMIT", 20)
	if err != nil {
		return Config{}, err
	}
	bidRateAuctionLimit, err := envInt("BID_RATE_AUCTION_LIMIT", 10)
	if err != nil {
		return Config{}, err
	}
	bidRateWindow, err := envDuration("BID_RATE_WINDOW", 5*time.Second)
	if err != nil {
		return Config{}, err
	}

	return Config{
		InstanceID:          envString("INSTANCE_ID", "api-local"),
		HTTPAddr:            envString("HTTP_ADDR", ":8080"),
		WorkerMetricsAddr:   envString("WORKER_METRICS_ADDR", ":9091"),
		MySQLDSN:            envString("MYSQL_DSN", "bidflow:bidflow@tcp(127.0.0.1:3306)/bidflow?charset=utf8mb4&parseTime=True&loc=UTC"),
		RedisAddr:           envString("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPass:           envString("REDIS_PASSWORD", ""),
		RedisDB:             redisDB,
		S3Endpoint:          envString("S3_ENDPOINT", "http://127.0.0.1:8333"),
		S3Bucket:            envString("S3_BUCKET", "bidflow-media"),
		S3AccessKey:         envString("S3_ACCESS_KEY", "bidflow"),
		S3SecretKey:         envString("S3_SECRET_KEY", "bidflowsecret"),
		S3Region:            envString("S3_REGION", "us-east-1"),
		SessionTTL:          sessionTTL,
		CookieSecure:        cookieSecure,
		AllowedOrigins:      splitCSV(envString("ALLOWED_ORIGIN", "http://localhost:8080,http://localhost:5173,http://localhost:18081,http://localhost:18082")),
		InitialBalanceFen:   initialBalance,
		BidRateUserLimit:    bidRateUserLimit,
		BidRateAuctionLimit: bidRateAuctionLimit,
		BidRateWindow:       bidRateWindow,
	}, nil
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func envString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return v, nil
}

func envInt64(key string, fallback int64) (int64, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return v, nil
}

func envBool(key string, fallback bool) (bool, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("parse %s: %w", key, err)
	}
	return v, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return v, nil
}
