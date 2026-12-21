// Package cache implementa o cache da listagem de vídeos em Redis.
package cache

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
)

// Redis guarda a listagem de vídeos por usuário. Falhas são apenas logadas: o cache é opcional.
type Redis struct {
	client *redis.Client
	ttl    time.Duration
	log    *slog.Logger
}

// NewRedis cria o cache.
func NewRedis(client *redis.Client, ttl time.Duration, log *slog.Logger) *Redis {
	return &Redis{client: client, ttl: ttl, log: log}
}

func key(userID string) string { return "videos:user:" + userID }

// GetList devolve a listagem em cache, se existir.
func (c *Redis) GetList(ctx context.Context, userID string) ([]domain.Video, bool) {
	raw, err := c.client.Get(ctx, key(userID)).Bytes()
	if err != nil {
		if err != redis.Nil {
			c.log.Warn("cache indisponível", "error", err)
		}
		return nil, false
	}
	var videos []domain.Video
	if err := json.Unmarshal(raw, &videos); err != nil {
		return nil, false
	}
	return videos, true
}

// SetList grava a listagem com TTL.
func (c *Redis) SetList(ctx context.Context, userID string, videos []domain.Video) {
	raw, err := json.Marshal(videos)
	if err != nil {
		return
	}
	if err := c.client.Set(ctx, key(userID), raw, c.ttl).Err(); err != nil {
		c.log.Warn("falha ao gravar cache", "error", err)
	}
}

// Invalidate remove a listagem do usuário.
func (c *Redis) Invalidate(ctx context.Context, userID string) {
	if err := c.client.Del(ctx, key(userID)).Err(); err != nil {
		c.log.Warn("falha ao invalidar cache", "error", err)
	}
}
