package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/processor/usecase"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

// fakeAck registra o ack/nack dado pelo consumidor.
type fakeAck struct {
	acked, nacked, requeue bool
}

func (a *fakeAck) Ack(uint64, bool) error { a.acked = true; return nil }
func (a *fakeAck) Nack(_ uint64, _ bool, requeue bool) error {
	a.nacked, a.requeue = true, requeue
	return nil
}
func (a *fakeAck) Reject(uint64, bool) error { return nil }

type fakeProc struct {
	err       error
	failed    bool
	gotAttemp int
}

func (p *fakeProc) Process(_ context.Context, _ messaging.VideoUploaded, attempt int) (usecase.Result, error) {
	p.gotAttemp = attempt
	return usecase.Result{FrameCount: 1}, p.err
}

func (p *fakeProc) Fail(context.Context, messaging.VideoUploaded, int, error) error {
	p.failed = true
	return nil
}

type fakePub struct {
	routingKey string
	headers    amqp.Table
	err        error
}

func (p *fakePub) Publish(_ context.Context, _, rk string, _ []byte, h amqp.Table) error {
	p.routingKey, p.headers = rk, h
	return p.err
}

func delivery(t *testing.T, attempt int) (amqp.Delivery, *fakeAck) {
	t.Helper()
	body, _ := json.Marshal(messaging.VideoUploaded{VideoID: "v1", StorageKey: "k"})
	ack := &fakeAck{}
	d := amqp.Delivery{Acknowledger: ack, Body: body}
	if attempt > 0 {
		d.Headers = amqp.Table{messaging.HeaderAttempt: int32(attempt)}
	}
	return d, ack
}

func newConsumer(proc JobProcessor, pub Publisher) *JobConsumer {
	return NewJobConsumer(proc, pub, 3, time.Minute, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestDecide(t *testing.T) {
	transient := errors.New("rede")
	permanent := fmt.Errorf("%w: corrompido", usecase.ErrInvalidVideo)
	if Decide(transient, 1, 3) != ActionRetry || Decide(transient, 2, 3) != ActionRetry {
		t.Fatal("falha transitória abaixo do limite deveria ser retentada")
	}
	if Decide(transient, 3, 3) != ActionFail {
		t.Fatal("última tentativa deveria falhar definitivamente")
	}
	if Decide(permanent, 1, 3) != ActionFail {
		t.Fatal("falha permanente não deveria ser retentada")
	}
}

func TestHandleSuccessAcks(t *testing.T) {
	proc := &fakeProc{}
	d, ack := delivery(t, 0)
	newConsumer(proc, &fakePub{}).Handle(d)
	if !ack.acked || proc.gotAttemp != 1 {
		t.Fatalf("esperava ack na 1ª tentativa: %+v attempt=%d", ack, proc.gotAttemp)
	}
}

func TestHandleTransientErrorSchedulesRetry(t *testing.T) {
	proc := &fakeProc{err: errors.New("minio fora")}
	pub := &fakePub{}
	d, ack := delivery(t, 1)
	newConsumer(proc, pub).Handle(d)

	if pub.routingKey != messaging.QueueProcessRetry || messaging.AttemptFromHeaders(pub.headers) != 2 {
		t.Fatalf("retry não agendado corretamente: rk=%s headers=%v", pub.routingKey, pub.headers)
	}
	if !ack.acked || proc.failed {
		t.Fatal("mensagem original deveria receber ack e não ser marcada como falha")
	}
}

func TestHandleLastAttemptMarksFailed(t *testing.T) {
	proc := &fakeProc{err: errors.New("minio fora")}
	pub := &fakePub{}
	d, ack := delivery(t, 2)
	newConsumer(proc, pub).Handle(d)
	if !proc.failed || !ack.acked || pub.routingKey != "" {
		t.Fatalf("esperava FAILED sem retry: failed=%v ack=%+v rk=%s", proc.failed, ack, pub.routingKey)
	}
}

func TestHandleRequeuesWhenRetryPublishFails(t *testing.T) {
	proc := &fakeProc{err: errors.New("minio fora")}
	d, ack := delivery(t, 0)
	newConsumer(proc, &fakePub{err: errors.New("broker fora")}).Handle(d)
	if !ack.nacked || !ack.requeue {
		t.Fatal("sem conseguir agendar retry, a mensagem deve voltar à fila (não pode ser perdida)")
	}
}

func TestHandleInvalidMessageGoesToDLQ(t *testing.T) {
	ack := &fakeAck{}
	newConsumer(&fakeProc{}, &fakePub{}).Handle(amqp.Delivery{Acknowledger: ack, Body: []byte("{lixo")})
	if !ack.nacked || ack.requeue {
		t.Fatal("mensagem inválida deveria ir para a DLQ (nack sem requeue)")
	}
}
