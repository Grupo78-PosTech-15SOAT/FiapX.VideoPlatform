// Package consumer consome os eventos de status publicados pelo worker.
package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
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
	// requeueDelay é a pausa antes de devolver um evento à fila após falha transitória.
	requeueDelay time.Duration
}

// NewStatusConsumer cria o consumidor.
func NewStatusConsumer(svc StatusApplier, log *slog.Logger) *StatusConsumer {
	return &StatusConsumer{svc: svc, log: log, requeueDelay: time.Second}
}

// Handle trata uma entrega: mensagens malformadas ou inválidas vão para a DLQ; falhas transitórias voltam para a fila.
func (c *StatusConsumer) Handle(d amqp.Delivery) {
	var evt messaging.VideoStatusChanged
	if err := json.Unmarshal(d.Body, &evt); err != nil {
		c.log.Error("evento de status malformado enviado à DLQ", "error", err)
		_ = d.Nack(false, false)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := c.svc.ApplyStatus(ctx, evt)
	switch {
	case err == nil:
		c.log.Info("status atualizado", "video_id", evt.VideoID, "status", evt.Status)
		_ = d.Ack(false)
	case errors.Is(err, domain.ErrInvalidStatusEvent):
		c.log.Error("evento de status inválido enviado à DLQ", "video_id", evt.VideoID, "error", err)
		_ = d.Nack(false, false)
	default:
		// Requeue sem limite é intencional: a falha é de infraestrutura (ex.: Postgres fora) e o evento
		// continua válido. Descartá-lo ou mandá-lo à DLQ deixaria o vídeo preso no status antigo; a
		// pausa evita girar a fila em alta velocidade enquanto o banco não volta.
		c.log.Warn("falha ao aplicar status; recolocando na fila", "video_id", evt.VideoID, "error", err)
		time.Sleep(c.requeueDelay)
		_ = d.Nack(false, true)
	}
}
