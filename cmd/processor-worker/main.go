// Comando processor-worker: consome video.process e gera o zip de frames. Escala horizontalmente.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	amqp "github.com/rabbitmq/amqp091-go"
	"golang.org/x/sync/errgroup"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/processor/adapter/archive"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/processor/adapter/consumer"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/processor/adapter/ffmpeg"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/processor/adapter/publisher"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/processor/usecase"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/config"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/httpx"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/logger"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/storage"
)

func main() {
	log := logger.New("processor-worker")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log); err != nil {
		log.Error("encerrando com erro", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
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

	extractor := ffmpeg.Extractor{Binary: config.String("FFMPEG_BIN", "ffmpeg"), FPS: config.String("FRAME_FPS", "1")}
	workDir := config.String("WORK_DIR", filepath.Join(os.TempDir(), "fiapx"))
	maxAttempts := config.Int("MAX_ATTEMPTS", 3)
	timeout := config.Duration("PROCESSING_TIMEOUT", 30*time.Minute)
	concurrency := config.Int("WORKER_CONCURRENCY", 2)

	// Cada sessão (conexão) com o RabbitMQ tem seu próprio canal de publicação.
	session := func(ctx context.Context, conn *amqp.Connection) error {
		pub, err := messaging.NewPublisher(conn)
		if err != nil {
			return err
		}
		defer pub.Close()
		proc := usecase.NewProcessor(store, extractor, archive.Zip{}, publisher.NewStatusPublisher(pub), workDir,
			func() time.Time { return time.Now().UTC() }, log)
		jobs := consumer.NewJobConsumer(proc, pub, maxAttempts, timeout, log)
		return messaging.Consume(ctx, conn, messaging.QueueProcess, concurrency, jobs.Handle)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpx.Health)
	mux.Handle("GET /metrics", promhttp.Handler())
	srv := &http.Server{Addr: config.String("METRICS_ADDR", ":9100"), Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	log.Info("worker iniciado", "concurrency", concurrency)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return httpx.Serve(gctx, srv, log) })
	g.Go(func() error {
		return messaging.RunWithReconnect(gctx, config.String("RABBITMQ_URL", "amqp://fiapx:fiapx@localhost:5672/"), log, session)
	})
	return g.Wait()
}
