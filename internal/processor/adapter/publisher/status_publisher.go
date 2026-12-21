// Package publisher publica eventos de status do processamento no RabbitMQ.
package publisher

import (
	"context"
	"encoding/json"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

// Publisher é o contrato mínimo de publicação.
type Publisher interface {
	Publish(ctx context.Context, exchange, routingKey string, body []byte, headers amqp.Table) error
}

// StatusPublisher publica VideoStatusChanged no exchange de eventos.
type StatusPublisher struct{ pub Publisher }

// NewStatusPublisher cria o publicador.
func NewStatusPublisher(pub Publisher) *StatusPublisher { return &StatusPublisher{pub: pub} }

// PublishStatus serializa e publica o evento com a routing key do status.
func (s *StatusPublisher) PublishStatus(ctx context.Context, evt messaging.VideoStatusChanged) error {
	body, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	return s.pub.Publish(ctx, messaging.ExchangeEvents, messaging.RoutingKeyForStatus(evt.Status), body, nil)
}
