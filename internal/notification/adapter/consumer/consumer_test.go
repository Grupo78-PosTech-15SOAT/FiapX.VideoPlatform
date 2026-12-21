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

type fakePub struct {
	calls                int
	exchange, routingKey string
	headers              amqp.Table
	err                  error
}

func (p *fakePub) Publish(_ context.Context, exchange, routingKey string, _ []byte, headers amqp.Table) error {
	p.calls++
	p.exchange, p.routingKey, p.headers = exchange, routingKey, headers
	return p.err
}

const maxAttempts = 5

func deliver(t *testing.T, h EventHandler, pub *fakePub, body []byte, headers amqp.Table) *fakeAck {
	t.Helper()
	ack := &fakeAck{}
	New(h, pub, maxAttempts, slog.New(slog.NewTextHandler(io.Discard, nil))).
		Handle(amqp.Delivery{Acknowledger: ack, Body: body, Headers: headers})
	return ack
}

var event, _ = json.Marshal(messaging.VideoStatusChanged{VideoID: "v1", Status: messaging.StatusFailed})

var errSMTP = errors.New("smtp fora")

func TestAcksWhenNotificationSentOrNotNeeded(t *testing.T) {
	for _, sent := range []bool{true, false} {
		pub := &fakePub{}
		if ack := deliver(t, fakeHandler{sent: sent}, pub, event, nil); !ack.acked || pub.calls != 0 {
			t.Fatalf("sent=%v: esperava ack sem retry", sent)
		}
	}
}

func TestMalformedEventGoesToDLQ(t *testing.T) {
	if ack := deliver(t, fakeHandler{}, &fakePub{}, []byte("x"), nil); !ack.nacked || ack.requeue {
		t.Fatal("evento malformado deve ir para a DLQ")
	}
}

func TestSendFailureSchedulesRetryWithIncrementedAttempt(t *testing.T) {
	pub := &fakePub{}
	ack := deliver(t, fakeHandler{err: errSMTP}, pub, event, amqp.Table{messaging.HeaderAttempt: int32(2)})
	if pub.exchange != "" || pub.routingKey != messaging.QueueNotificationRetry {
		t.Fatalf("retry deveria ir para %s: %q/%q", messaging.QueueNotificationRetry, pub.exchange, pub.routingKey)
	}
	if got := messaging.AttemptFromHeaders(pub.headers); got != 3 {
		t.Fatalf("x-attempt esperado 3, obtido %d", got)
	}
	if !ack.acked || ack.nacked {
		t.Fatal("a original deve ser confirmada após o retry ser publicado")
	}
}

func TestSendFailureGoesToDLQAfterMaxAttempts(t *testing.T) {
	pub := &fakePub{}
	ack := deliver(t, fakeHandler{err: errSMTP}, pub, event, amqp.Table{messaging.HeaderAttempt: int32(maxAttempts - 1)})
	if pub.calls != 0 || !ack.nacked || ack.requeue {
		t.Fatal("esgotadas as tentativas, o evento deve ir para a DLQ sem novo retry")
	}
}

func TestRetryPublishFailureRequeuesOriginal(t *testing.T) {
	pub := &fakePub{err: errors.New("broker fora")}
	if ack := deliver(t, fakeHandler{err: errSMTP}, pub, event, nil); ack.acked || !ack.nacked || !ack.requeue {
		t.Fatal("sem confirmar o retry, a original deve voltar à fila (não pode ser perdida)")
	}
}
