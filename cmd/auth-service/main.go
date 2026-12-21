// Comando auth-service: cadastro de usuários e emissão de JWT.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/crypto/bcrypt"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/adapter/httpapi"
	authpg "github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/adapter/postgres"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/adapter/security"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/usecase"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/auth"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/config"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/httpx"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/logger"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/postgres"
)

func main() {
	log := logger.New("auth-service")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log); err != nil {
		log.Error("encerrando com erro", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	db, err := postgres.Connect(ctx, config.String("DATABASE_URL", "postgres://auth_user:auth_pass@localhost:5432/auth_db?sslmode=disable"), log)
	if err != nil {
		return err
	}
	defer db.Close()

	tokens, err := auth.NewJWT(config.String("JWT_SECRET", ""), config.Duration("JWT_TTL", 24*time.Hour))
	if err != nil {
		return err
	}

	svc := usecase.NewService(
		authpg.NewUserRepository(db),
		security.BcryptHasher{Cost: config.Int("BCRYPT_COST", bcrypt.DefaultCost)},
		tokens,
		func() string { return uuid.NewString() },
		func() time.Time { return time.Now().UTC() },
	)

	mux := http.NewServeMux()
	httpapi.NewHandler(svc, log).Register(mux)
	mux.HandleFunc("GET /health", httpx.Health)
	mux.Handle("GET /metrics", promhttp.Handler())

	srv := &http.Server{
		Addr:              config.String("HTTP_ADDR", ":8080"),
		Handler:           httpx.Chain(mux, httpx.Recover(log), httpx.Logging(log), httpx.Metrics()),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return httpx.Serve(ctx, srv, log)
}
