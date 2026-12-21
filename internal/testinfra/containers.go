// Package testinfra sobe dependências reais (PostgreSQL, Redis) em contêineres para testes de integração.
// Os testes são ignorados automaticamente quando não há Docker disponível.
package testinfra

import (
	"context"
	"net/url"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
)

// Postgres sobe um PostgreSQL executando os scripts reais de db/init (os mesmos do docker-compose)
// e devolve um pool conectado ao banco/usuário informados, por exemplo ("auth_db", "auth_user", "auth_pass").
func Postgres(t *testing.T, database, user, password string) *pgxpool.Pool {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()

	scripts, err := filepath.Glob(filepath.Join(repoRoot(), "db", "init", "*.sql"))
	if err != nil || len(scripts) == 0 {
		t.Fatalf("scripts de db/init não encontrados: %v", err)
	}
	sort.Strings(scripts)

	c, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithUsername("postgres"),
		tcpostgres.WithPassword("postgres"),
		tcpostgres.WithInitScripts(scripts...),
		tcpostgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, c)
	if err != nil {
		t.Fatalf("subir PostgreSQL: %v", err)
	}

	raw, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	dsn, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	dsn.User = url.UserPassword(user, password)
	dsn.Path = "/" + database

	pool, err := pgxpool.New(ctx, dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	pingCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		t.Fatalf("conectar em %s: %v", database, err)
	}
	return pool
}

// Redis sobe um Redis e devolve um cliente conectado.
func Redis(t *testing.T) *redis.Client {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()

	c, err := tcredis.Run(ctx, "redis:7-alpine")
	testcontainers.CleanupContainer(t, c)
	if err != nil {
		t.Fatalf("subir Redis: %v", err)
	}
	uri, err := c.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := redis.ParseURL(uri)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}
