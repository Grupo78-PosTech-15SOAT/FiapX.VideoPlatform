// Package consumer consome os eventos de status publicados pelo worker.
package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

// StatusApplier aplica eventos de status.
type StatusApplier interface {
	ApplyStatus(ctx context.Context, evt messaging.VideoStatusChanged) error
}

// StatusConsumer atualiza o banco a partir da fila video.status.
type StatusConsumer struct {
	svc StatusApplier
	log *slog.Logger
}

// NewStatusConsumer cria o consumidor.
func NewStatusConsumer(svc StatusApplier, log *slog.Logger) *StatusConsumer {
	return &StatusConsumer{svc: svc, log: log}
}

// Handle trata uma entrega: mensagens malformadas vão para a DLQ; falhas transitórias voltam para a fila.
func (c *StatusConsumer) Handle(d amqp.Delivery) {
	var evt messaging.VideoStatusChanged
	if err := json.Unmarshal(d.Body, &evt); err != nil {
		c.log.Error("evento de status malformado enviado à DLQ", "error", err)
		_ = d.Nack(false, false)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.svc.ApplyStatus(ctx, evt); err != nil {
		c.log.Warn("falha ao aplicar status; recolocando na fila", "video_id", evt.VideoID, "error", err)
		time.Sleep(time.Second)
		_ = d.Nack(false, true)
		return
	}
	c.log.Info("status atualizado", "video_id", evt.VideoID, "status", evt.Status)
	_ = d.Ack(false)
}
