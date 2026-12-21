// Comando notification-service: envia e-mails quando um vídeo falha (e, opcionalmente, quando conclui).
package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	amqp "github.com/rabbitmq/amqp091-go"
	"golang.org/x/sync/errgroup"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/notification/adapter/consumer"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/notification/adapter/smtp"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/notification/usecase"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/config"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/httpx"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/logger"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

func main() {
	log := logger.New("notification-service")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log); err != nil {
		log.Error("encerrando com erro", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	smtpAddr := config.String("SMTP_ADDR", "localhost:1025")
	host, _, _ := net.SplitHostPort(smtpAddr)
	mailer := smtp.Mailer{
		Addr:     smtpAddr,
		Host:     host,
		From:     config.String("SMTP_FROM", "FIAP X <no-reply@fiapx.local>"),
		Username: config.String("SMTP_USERNAME", ""),
		Password: config.String("SMTP_PASSWORD", ""),
		// Em produção, ative para nunca enviar credenciais ou conteúdo em texto claro.
		RequireTLS: config.Bool("SMTP_REQUIRE_TLS", false),
	}
	notifier := usecase.NewNotifier(mailer, config.String("APP_URL", "http://localhost:8080"), config.Bool("NOTIFY_ON_SUCCESS", true))
	maxAttempts := config.Int("NOTIFY_MAX_ATTEMPTS", 5)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpx.Health)
	mux.Handle("GET /metrics", promhttp.Handler())
	srv := &http.Server{Addr: config.String("METRICS_ADDR", ":9100"), Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return httpx.Serve(gctx, srv, log) })
	workers := config.Int("CONSUMERS", 2)
	g.Go(func() error {
		return messaging.RunWithReconnect(gctx, config.String("RABBITMQ_URL", "amqp://fiapx:fiapx@localhost:5672/"), log,
			func(ctx context.Context, conn *amqp.Connection) error {
				pub, err := messaging.NewPublisher(conn)
				if err != nil {
					return err
				}
				defer pub.Close()
				c := consumer.New(notifier, pub, maxAttempts, log)
				return messaging.Consume(ctx, conn, messaging.QueueNotification, workers, c.Handle)
			})
	})
	return g.Wait()
}
