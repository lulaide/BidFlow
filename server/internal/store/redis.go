package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const sessionKeyPrefix = "bidflow:session:"

func OpenRedis(ctx context.Context, addr, password string, db int) (*redis.Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     password,
		DB:           db,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
	})

	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	return client, nil
}

type SessionStore interface {
	CreateSession(ctx context.Context, userID uint64, ttl time.Duration) (string, error)
	GetSession(ctx context.Context, rawToken string) (userID uint64, found bool, err error)
	DeleteSession(ctx context.Context, rawToken string) error
}

type RedisSessionStore struct {
	client *redis.Client
}

func NewRedisSessionStore(client *redis.Client) *RedisSessionStore {
	return &RedisSessionStore{client: client}
}

func (s *RedisSessionStore) CreateSession(ctx context.Context, userID uint64, ttl time.Duration) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	rawToken := base64.RawURLEncoding.EncodeToString(buf)
	key := sessionRedisKey(rawToken)

	if err := s.client.Set(ctx, key, strconv.FormatUint(userID, 10), ttl).Err(); err != nil {
		return "", fmt.Errorf("store session in redis: %w", err)
	}
	return rawToken, nil
}

func (s *RedisSessionStore) GetSession(ctx context.Context, rawToken string) (uint64, bool, error) {
	if rawToken == "" {
		return 0, false, nil
	}
	val, err := s.client.Get(ctx, sessionRedisKey(rawToken)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("read session from redis: %w", err)
	}
	userID, err := strconv.ParseUint(val, 10, 64)
	if err != nil {
		return 0, false, nil
	}
	return userID, true, nil
}

func (s *RedisSessionStore) DeleteSession(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	if err := s.client.Del(ctx, sessionRedisKey(rawToken)).Err(); err != nil {
		return fmt.Errorf("delete session from redis: %w", err)
	}
	return nil
}

func sessionRedisKey(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return sessionKeyPrefix + hex.EncodeToString(sum[:])
}
