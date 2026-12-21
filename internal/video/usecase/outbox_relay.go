package usecase

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var outboxPublished = promauto.NewCounter(prometheus.CounterOpts{
	Name: "outbox_events_published_total",
	Help: "Eventos do outbox publicados no RabbitMQ.",
})

// PublishFunc publica um evento e retorna nil somente após a confirmação do broker.
type PublishFunc func(ctx context.Context, routingKey string, payload []byte) error

// OutboxStore lê eventos pendentes e os marca como publicados.
type OutboxStore interface {
	// RelayPending publica até limit eventos pendentes e devolve quantos foram publicados.
	RelayPending(ctx context.Context, limit int, publish PublishFunc) (int, error)
}

// OutboxRelay publica periodicamente os eventos gravados no outbox.
// Garante que nenhum upload aceito se perca, mesmo se o RabbitMQ estiver indisponível no momento do upload.
type OutboxRelay struct {
	store    OutboxStore
	publish  PublishFunc
	interval time.Duration
	batch    int
	log      *slog.Logger
}

// NewOutboxRelay cria o relay.
func NewOutboxRelay(store OutboxStore, publish PublishFunc, interval time.Duration, batch int, log *slog.Logger) *OutboxRelay {
	return &OutboxRelay{store: store, publish: publish, interval: interval, batch: batch, log: log}
}

// Run executa até ctx ser cancelado.
func (r *OutboxRelay) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		n, err := r.store.RelayPending(ctx, r.batch, r.publish)
		if n > 0 {
			outboxPublished.Add(float64(n))
		}
		if err != nil && ctx.Err() == nil {
			r.log.Warn("falha ao publicar eventos do outbox", "error", err, "published", n)
		}
		if err == nil && n == r.batch {
			continue // ainda há eventos pendentes: drena sem esperar
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
