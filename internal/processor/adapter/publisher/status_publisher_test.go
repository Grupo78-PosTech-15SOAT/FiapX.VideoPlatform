package publisher

import (
	"context"
	"encoding/json"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

type capture struct {
	exchange, routingKey string
	body                 []byte
}

func (c *capture) Publish(_ context.Context, exchange, rk string, body []byte, _ amqp.Table) error {
	c.exchange, c.routingKey, c.body = exchange, rk, body
	return nil
}

func TestPublishStatusUsesRoutingKeyOfStatus(t *testing.T) {
	cases := map[string]string{
		messaging.StatusProcessing: messaging.RKVideoProcessing,
		messaging.StatusDone:       messaging.RKVideoDone,
		messaging.StatusFailed:     messaging.RKVideoFailed,
	}
	for status, rk := range cases {
		c := &capture{}
		if err := NewStatusPublisher(c).PublishStatus(context.Background(), messaging.VideoStatusChanged{VideoID: "v1", Status: status}); err != nil {
			t.Fatal(err)
		}
		var got messaging.VideoStatusChanged
		_ = json.Unmarshal(c.body, &got)
		if c.exchange != messaging.ExchangeEvents || c.routingKey != rk || got.VideoID != "v1" || got.Status != status {
			t.Fatalf("%s: publicação inesperada %+v", status, c)
		}
	}
}
