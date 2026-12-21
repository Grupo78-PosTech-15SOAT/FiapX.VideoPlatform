package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

type fakeAck struct{ acked, nacked, requeue bool }

func (a *fakeAck) Ack(uint64, bool) error { a.acked = true; return nil }
func (a *fakeAck) Nack(_ uint64, _ bool, requeue bool) error {
	a.nacked, a.requeue = true, requeue
	return nil
}
func (a *fakeAck) Reject(uint64, bool) error { return nil }

type fakeApplier struct {
	err error
	got messaging.VideoStatusChanged
}

func (f *fakeApplier) ApplyStatus(_ context.Context, evt messaging.VideoStatusChanged) error {
	f.got = evt
	return f.err
}

func handle(t *testing.T, applier *fakeApplier, body []byte) *fakeAck {
	t.Helper()
	ack := &fakeAck{}
	c := NewStatusConsumer(applier, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.requeueDelay = 0
	c.Handle(amqp.Delivery{Acknowledger: ack, Body: body})
	return ack
}

func TestStatusConsumerAcksAppliedEvent(t *testing.T) {
	applier := &fakeApplier{}
	body, _ := json.Marshal(messaging.VideoStatusChanged{VideoID: "v1", Status: messaging.StatusDone})
	if ack := handle(t, applier, body); !ack.acked || applier.got.VideoID != "v1" {
		t.Fatalf("esperava ack após aplicar o status: %+v", ack)
	}
}

func TestStatusConsumerRequeuesOnTransientError(t *testing.T) {
	body, _ := json.Marshal(messaging.VideoStatusChanged{VideoID: "v1", Status: messaging.StatusDone})
	if ack := handle(t, &fakeApplier{err: errors.New("db fora")}, body); !ack.nacked || !ack.requeue {
		t.Fatal("falha transitória deve devolver a mensagem à fila")
	}
}

func TestStatusConsumerSendsMalformedToDLQ(t *testing.T) {
	if ack := handle(t, &fakeApplier{}, []byte("{")); !ack.nacked || ack.requeue {
		t.Fatal("mensagem malformada deve ir para a DLQ")
	}
}

func TestStatusConsumerSendsInvalidEventToDLQ(t *testing.T) {
	body, _ := json.Marshal(messaging.VideoStatusChanged{VideoID: "v1", Status: "XYZ"})
	err := fmt.Errorf("%w: status XYZ", domain.ErrInvalidStatusEvent)
	if ack := handle(t, &fakeApplier{err: err}, body); !ack.nacked || ack.requeue {
		t.Fatal("evento de status inválido deve ir para a DLQ, não voltar à fila")
	}
}
