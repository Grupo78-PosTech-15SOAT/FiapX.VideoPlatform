// Package consumer consome a fila notification.events.
package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

var sent = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "notifications_sent_total",
	Help: "Notificações enviadas por status do vídeo e resultado.",
}, []string{"status", "result"})

// EventHandler trata eventos de status.
type EventHandler interface {
	Handle(ctx context.Context, evt messaging.VideoStatusChanged) (bool, error)
}

// Publisher republica mensagens na fila de retry.
type Publisher interface {
	Publish(ctx context.Context, exchange, routingKey string, body []byte, headers amqp.Table) error
}

// Consumer envia notificações a partir dos eventos de status.
type Consumer struct {
	handler     EventHandler
	pub         Publisher
	maxAttempts int
	log         *slog.Logger
}

// New cria o consumidor. Falhas de envio são retentadas até maxAttempts vezes no total.
func New(handler EventHandler, pub Publisher, maxAttempts int, log *slog.Logger) *Consumer {
	return &Consumer{handler: handler, pub: pub, maxAttempts: maxAttempts, log: log}
}

// Handle trata uma entrega. Falhas de envio são republicadas em notification.events.retry
// (espera de messaging.RetryDelay) com x-attempt incrementado; esgotadas as tentativas, o evento vai à DLQ.
func (c *Consumer) Handle(d amqp.Delivery) {
	var evt messaging.VideoStatusChanged
	if err := json.Unmarshal(d.Body, &evt); err != nil {
		c.log.Error("evento malformado enviado à DLQ", "error", err)
		_ = d.Nack(false, false)
		return
	}
	attempt := messaging.AttemptFromHeaders(d.Headers) + 1
	log := c.log.With("video_id", evt.VideoID, "attempt", attempt)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ok, err := c.handler.Handle(ctx, evt)
	if err == nil {
		if ok {
			sent.WithLabelValues(evt.Status, "sent").Inc()
			log.Info("notificação enviada", "status", evt.Status)
		}
		_ = d.Ack(false)
		return
	}

	sent.WithLabelValues(evt.Status, "error").Inc()
	if attempt >= c.maxAttempts {
		log.Error("falha definitiva ao enviar notificação; evento enviado à DLQ", "error", err)
		_ = d.Nack(false, false)
		return
	}

	log.Warn("falha ao enviar notificação; agendando nova tentativa", "error", err, "retry_in", messaging.RetryDelay.String())
	pubCtx, pubCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer pubCancel()
	headers := amqp.Table{messaging.HeaderAttempt: int32(attempt)}
	if perr := c.pub.Publish(pubCtx, "", messaging.QueueNotificationRetry, d.Body, headers); perr != nil {
		log.Error("falha ao agendar retry; devolvendo à fila", "error", perr)
		_ = d.Nack(false, true)
		return
	}
	// Só confirma a original depois do broker confirmar a cópia na fila de retry (publisher confirms).
	_ = d.Ack(false)
}
