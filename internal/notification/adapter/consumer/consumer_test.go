package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

type fakeAck struct{ acked, nacked, requeue bool }

func (a *fakeAck) Ack(uint64, bool) error { a.acked = true; return nil }
func (a *fakeAck) Nack(_ uint64, _ bool, requeue bool) error {
	a.nacked, a.requeue = true, requeue
	return nil
}
func (a *fakeAck) Reject(uint64, bool) error { return nil }

type fakeHandler struct {
	sent bool
	err  error
}

func (f fakeHandler) Handle(context.Context, messaging.VideoStatusChanged) (bool, error) {
	return f.sent, f.err
}

func deliver(t *testing.T, h EventHandler, body []byte) *fakeAck {
	t.Helper()
	ack := &fakeAck{}
	New(h, slog.New(slog.NewTextHandler(io.Discard, nil))).Handle(amqp.Delivery{Acknowledger: ack, Body: body})
	return ack
}

var event, _ = json.Marshal(messaging.VideoStatusChanged{VideoID: "v1", Status: messaging.StatusFailed})

func TestAcksWhenNotificationSentOrNotNeeded(t *testing.T) {
	for _, sent := range []bool{true, false} {
		if ack := deliver(t, fakeHandler{sent: sent}, event); !ack.acked {
			t.Fatalf("sent=%v: esperava ack", sent)
		}
	}
}

func TestMalformedEventGoesToDLQ(t *testing.T) {
	if ack := deliver(t, fakeHandler{}, []byte("x")); !ack.nacked || ack.requeue {
		t.Fatal("evento malformado deve ir para a DLQ")
	}
}

func TestSendFailureIsRequeued(t *testing.T) {
	if testing.Short() {
		t.Skip("aguarda a pausa de 5s antes do requeue")
	}
	if ack := deliver(t, fakeHandler{err: errors.New("smtp fora")}, event); !ack.nacked || !ack.requeue {
		t.Fatal("falha no envio deve devolver o evento à fila (não pode ser perdido)")
	}
}
