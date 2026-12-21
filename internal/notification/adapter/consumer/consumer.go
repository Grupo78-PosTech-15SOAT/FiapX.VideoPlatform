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

// Consumer envia notificações a partir dos eventos de status.
type Consumer struct {
	handler EventHandler
	log     *slog.Logger
}

// New cria o consumidor.
func New(handler EventHandler, log *slog.Logger) *Consumer {
	return &Consumer{handler: handler, log: log}
}

// Handle trata uma entrega; falhas de envio voltam para a fila após uma pausa.
func (c *Consumer) Handle(d amqp.Delivery) {
	var evt messaging.VideoStatusChanged
	if err := json.Unmarshal(d.Body, &evt); err != nil {
		c.log.Error("evento malformado enviado à DLQ", "error", err)
		_ = d.Nack(false, false)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ok, err := c.handler.Handle(ctx, evt)
	if err != nil {
		sent.WithLabelValues(evt.Status, "error").Inc()
		c.log.Warn("falha ao enviar notificação; nova tentativa em breve", "video_id", evt.VideoID, "error", err)
		time.Sleep(5 * time.Second)
		_ = d.Nack(false, true)
		return
	}
	if ok {
		sent.WithLabelValues(evt.Status, "sent").Inc()
		c.log.Info("notificação enviada", "video_id", evt.VideoID, "status", evt.Status)
	}
	_ = d.Ack(false)
}
