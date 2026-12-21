package messaging

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Session é executada enquanto a conexão com o RabbitMQ estiver ativa. Deve retornar quando ctx
// for cancelado (encerramento ou queda da conexão).
type Session func(ctx context.Context, conn *amqp.Connection) error

// RunWithReconnect mantém uma conexão com o RabbitMQ, declara a topologia e executa session.
// Se o broker cair, reconecta com backoff exponencial (até 30s) e executa session novamente,
// sem derrubar o processo: a API HTTP continua atendendo e o outbox acumula os eventos.
func RunWithReconnect(ctx context.Context, url string, log *slog.Logger, session Session) error {
	backoff := time.Second
	for {
		conn, err := amqp.Dial(url)
		if err != nil {
			log.Warn("RabbitMQ indisponível; nova tentativa", "error", err, "retry_in", backoff.String())
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 30*time.Second)
			continue
		}
		backoff = time.Second
		log.Info("conectado ao RabbitMQ")
		err = runSession(ctx, conn, session)
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil
		}
		log.Warn("conexão com RabbitMQ perdida; reconectando", "error", err)
	}
}

func runSession(ctx context.Context, conn *amqp.Connection, session Session) error {
	if err := DeclareTopology(conn); err != nil {
		return err
	}
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	closed := conn.NotifyClose(make(chan *amqp.Error, 1))
	go func() {
		select {
		case <-closed:
			cancel()
		case <-sctx.Done():
		}
	}()
	return session(sctx, conn)
}

// DeclareTopology declara (de forma idempotente) exchanges, filas e bindings. Todas as filas são duráveis.
func DeclareTopology(conn *amqp.Connection) error {
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer ch.Close()

	if err := ch.ExchangeDeclare(ExchangeEvents, amqp.ExchangeTopic, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declarar exchange %s: %w", ExchangeEvents, err)
	}
	if err := ch.ExchangeDeclare(ExchangeDLX, amqp.ExchangeFanout, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declarar exchange %s: %w", ExchangeDLX, err)
	}

	withDLX := amqp.Table{"x-dead-letter-exchange": ExchangeDLX}
	queues := []struct {
		name     string
		args     amqp.Table
		bindings []string
	}{
		{QueueProcess, withDLX, []string{RKVideoUploaded}},
		{QueueStatus, withDLX, []string{RKVideoProcessing, RKVideoDone, RKVideoFailed}},
		{QueueNotification, withDLX, []string{RKVideoDone, RKVideoFailed}},
		// Mensagens expiram após RetryDelay e voltam ao exchange como video.uploaded (fila de espera).
		{QueueProcessRetry, amqp.Table{
			"x-message-ttl":             int64(RetryDelay / time.Millisecond),
			"x-dead-letter-exchange":    ExchangeEvents,
			"x-dead-letter-routing-key": RKVideoUploaded,
		}, nil},
		// Retry de notificações: volta pelo exchange padrão direto para notification.events, sem
		// reentregar o evento (video.done/video.failed) também em video.status.
		{QueueNotificationRetry, amqp.Table{
			"x-message-ttl":             int64(RetryDelay / time.Millisecond),
			"x-dead-letter-exchange":    "",
			"x-dead-letter-routing-key": QueueNotification,
		}, nil},
	}
	for _, q := range queues {
		if _, err := ch.QueueDeclare(q.name, true, false, false, false, q.args); err != nil {
			return fmt.Errorf("declarar fila %s: %w", q.name, err)
		}
		for _, rk := range q.bindings {
			if err := ch.QueueBind(q.name, rk, ExchangeEvents, false, nil); err != nil {
				return fmt.Errorf("bind %s -> %s: %w", q.name, rk, err)
			}
		}
	}

	if _, err := ch.QueueDeclare(QueueDLQ, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declarar fila %s: %w", QueueDLQ, err)
	}
	return ch.QueueBind(QueueDLQ, "", ExchangeDLX, false, nil)
}

// Publisher publica mensagens persistentes aguardando a confirmação do broker (publisher confirms).
type Publisher struct {
	mu sync.Mutex
	ch *amqp.Channel
}

// NewPublisher abre um canal em modo confirm.
func NewPublisher(conn *amqp.Connection) (*Publisher, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	if err := ch.Confirm(false); err != nil {
		return nil, fmt.Errorf("habilitar confirms: %w", err)
	}
	return &Publisher{ch: ch}, nil
}

// Publish envia body ao exchange e só retorna nil depois do ack do broker.
func (p *Publisher) Publish(ctx context.Context, exchange, routingKey string, body []byte, headers amqp.Table) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	confirm, err := p.ch.PublishWithDeferredConfirmWithContext(ctx, exchange, routingKey, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Timestamp:    time.Now(),
		Headers:      headers,
		Body:         body,
	})
	if err != nil {
		return fmt.Errorf("publicar %s: %w", routingKey, err)
	}
	acked, err := confirm.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("aguardar confirm de %s: %w", routingKey, err)
	}
	if !acked {
		return errors.New("mensagem recusada pelo broker")
	}
	return nil
}

// Close fecha o canal de publicação.
func (p *Publisher) Close() error { return p.ch.Close() }

// Handler trata uma entrega e é responsável por dar Ack/Nack.
type Handler func(d amqp.Delivery)

// Consume consome queue com `workers` goroutines concorrentes (prefetch = workers).
// Retorna quando ctx é cancelado (após concluir as mensagens em andamento) ou quando o canal cai.
func Consume(ctx context.Context, conn *amqp.Connection, queue string, workers int, h Handler) error {
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer ch.Close()
	if err := ch.Qos(workers, 0, false); err != nil {
		return err
	}
	tag := fmt.Sprintf("%s-%d", queue, time.Now().UnixNano())
	deliveries, err := ch.Consume(queue, tag, false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consumir %s: %w", queue, err)
	}

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range deliveries {
				h(d)
			}
		}()
	}

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()

	select {
	case <-ctx.Done():
		// Para de receber novas mensagens; as já entregues são concluídas antes de sair.
		_ = ch.Cancel(tag, false)
		<-done
		return nil
	case <-done:
		return errors.New("canal de consumo encerrado pelo broker")
	}
}

// AttemptFromHeaders lê o contador de tentativas gravado em HeaderAttempt.
func AttemptFromHeaders(h amqp.Table) int {
	switch v := h[HeaderAttempt].(type) {
	case int32:
		return int(v)
	case int64:
		return int(v)
	case int:
		return v
	default:
		return 0
	}
}
