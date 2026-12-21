package cache

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/testinfra"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// Teste de integração: Redis real.
func TestRedisCacheIntegration(t *testing.T) {
	c := NewRedis(testinfra.Redis(t), time.Minute, quiet)
	ctx := context.Background()
	videos := []domain.Video{{ID: "v1", UserID: "u1", OriginalFilename: "a.mp4", Status: domain.StatusDone, FrameCount: 3}}

	if _, ok := c.GetList(ctx, "u1"); ok {
		t.Fatal("cache deveria começar vazio")
	}
	c.SetList(ctx, "u1", videos)
	got, ok := c.GetList(ctx, "u1")
	if !ok || len(got) != 1 || got[0] != videos[0] {
		t.Fatalf("cache divergente: %+v %v", got, ok)
	}
	if _, ok := c.GetList(ctx, "u2"); ok {
		t.Fatal("cache é por usuário")
	}
	c.Invalidate(ctx, "u1")
	if _, ok := c.GetList(ctx, "u1"); ok {
		t.Fatal("cache deveria ter sido invalidado")
	}
}

func TestRedisCacheExpires(t *testing.T) {
	c := NewRedis(testinfra.Redis(t), 500*time.Millisecond, quiet)
	ctx := context.Background()
	c.SetList(ctx, "u1", []domain.Video{{ID: "v1"}})
	time.Sleep(time.Second)
	if _, ok := c.GetList(ctx, "u1"); ok {
		t.Fatal("cache deveria expirar após o TTL")
	}
}

// Redis indisponível não pode derrubar a API: o cache é opcional.
func TestRedisCacheUnavailableIsIgnored(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	defer client.Close()
	c := NewRedis(client, time.Minute, quiet)
	ctx := context.Background()
	c.SetList(ctx, "u1", []domain.Video{{ID: "v1"}})
	c.Invalidate(ctx, "u1")
	if _, ok := c.GetList(ctx, "u1"); ok {
		t.Fatal("sem Redis, GetList deve indicar ausência de cache")
	}
}
