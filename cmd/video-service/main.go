// Comando video-service: upload, listagem de status e download dos zips; publica eventos via outbox.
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
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/adapter/cache"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/adapter/consumer"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/adapter/httpapi"
	videopg "github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/adapter/postgres"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/usecase"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/auth"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/config"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/httpx"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/logger"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/postgres"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/storage"
)

func main() {
	log := logger.New("video-service")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log); err != nil {
		log.Error("encerrando com erro", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	db, err := postgres.Connect(ctx, config.String("DATABASE_URL", "postgres://video_user:video_pass@localhost:5432/video_db?sslmode=disable"), log)
	if err != nil {
		return err
	}
	defer db.Close()

	rdb := redis.NewClient(&redis.Options{Addr: config.String("REDIS_ADDR", "localhost:6379")})
	defer rdb.Close()

	store, err := storage.NewMinIO(ctx, storage.Config{
		Endpoint:  config.String("MINIO_ENDPOINT", "localhost:9000"),
		AccessKey: config.String("MINIO_ACCESS_KEY", "minioadmin"),
		SecretKey: config.String("MINIO_SECRET_KEY", "minioadmin"),
		Bucket:    config.String("MINIO_BUCKET", "fiapx-videos"),
		UseSSL:    config.Bool("MINIO_USE_SSL", false),
	}, log)
	if err != nil {
		return err
	}

	tokens, err := auth.NewJWT(config.String("JWT_SECRET", ""), time.Hour)
	if err != nil {
		return err
	}

	repo := videopg.NewRepository(db)
	maxBytes := int64(config.Int("MAX_UPLOAD_MB", 1024)) << 20
	svc := usecase.NewService(usecase.Options{
		Repo:     repo,
		Storage:  store,
		Cache:    cache.NewRedis(rdb, config.Duration("CACHE_TTL", 30*time.Second), log),
		MaxBytes: maxBytes,
		NewID:    func() string { return uuid.NewString() },
		Now:      func() time.Time { return time.Now().UTC() },
		Log:      log,
	})

	statusConsumer := consumer.NewStatusConsumer(svc, log)
	statusWorkers := config.Int("STATUS_CONSUMERS", 4)
	outboxInterval := config.Duration("OUTBOX_INTERVAL", time.Second)

	// Sessão de mensageria: relay do outbox + consumo de status. Independente da API HTTP:
	// se o RabbitMQ cair, a API continua aceitando uploads e os eventos aguardam no outbox.
	broker := func(ctx context.Context, conn *amqp.Connection) error {
		publisher, err := messaging.NewPublisher(conn)
		if err != nil {
			return err
		}
		defer publisher.Close()
		publish := func(ctx context.Context, rk string, payload []byte) error {
			return publisher.Publish(ctx, messaging.ExchangeEvents, rk, payload, nil)
		}
		relay := usecase.NewOutboxRelay(repo, publish, outboxInterval, 50, log)

		g, gctx := errgroup.WithContext(ctx)
		g.Go(func() error { relay.Run(gctx); return nil })
		g.Go(func() error {
			return messaging.Consume(gctx, conn, messaging.QueueStatus, statusWorkers, statusConsumer.Handle)
		})
		return g.Wait()
	}

	mux := http.NewServeMux()
	// +1 MiB de folga para os cabeçalhos multipart.
	httpapi.NewHandler(svc, maxBytes+(1<<20), config.String("PUBLIC_BASE_PATH", "/api"), log).Register(mux, httpx.RequireAuth(tokens))
	mux.HandleFunc("GET /health", httpx.Health)
	mux.Handle("GET /metrics", promhttp.Handler())
	srv := &http.Server{
		Addr:              config.String("HTTP_ADDR", ":8080"),
		Handler:           httpx.Chain(mux, httpx.Recover(log), httpx.Logging(log), httpx.Metrics()),
		ReadHeaderTimeout: 10 * time.Second,
	}

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return httpx.Serve(gctx, srv, log) })
	g.Go(func() error {
		return messaging.RunWithReconnect(gctx, config.String("RABBITMQ_URL", "amqp://fiapx:fiapx@localhost:5672/"), log, broker)
	})
	return g.Wait()
}
