// Package postgres cria o pool de conexões com retry na inicialização.
package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Connect abre o pool e aguarda o banco ficar disponível (até ~60s).
func Connect(ctx context.Context, dsn string, log *slog.Logger) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("configurar pool: %w", err)
	}
	for attempt := 1; attempt <= 30; attempt++ {
		if err = pool.Ping(ctx); err == nil {
			return pool, nil
		}
		log.Warn("aguardando PostgreSQL", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			pool.Close()
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	pool.Close()
	return nil, fmt.Errorf("PostgreSQL indisponível: %w", err)
}
