// Package consumer consome a fila video.process aplicando a política de retry.
package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/processor/usecase"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

var (
	processed = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "videos_processed_total",
		Help: "Vídeos processados por resultado (success, retry, failed, invalid).",
	}, []string{"result"})
	duration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "video_processing_duration_seconds",
		Help:    "Tempo de processamento de um vídeo.",
		Buckets: []float64{1, 2, 5, 10, 30, 60, 120, 300, 600},
	})
	inFlight = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "video_processing_in_flight",
		Help: "Vídeos sendo processados neste instante.",
	})
)

// JobProcessor é o contrato do caso de uso.
type JobProcessor interface {
	Process(ctx context.Context, job messaging.VideoUploaded, attempt int) (usecase.Result, error)
	Fail(ctx context.Context, job messaging.VideoUploaded, attempt int, cause error) error
}

// Publisher republica mensagens na fila de retry.
type Publisher interface {
	Publish(ctx context.Context, exchange, routingKey string, body []byte, headers amqp.Table) error
}

// Action é a decisão tomada após uma falha.
type Action int

// Ações possíveis após uma falha de processamento.
const (
	ActionRetry Action = iota
	ActionFail
)

// Decide define se a falha deve ser retentada ou marcada como definitiva.
func Decide(err error, attempt, maxAttempts int) Action {
	if usecase.IsPermanent(err) || attempt >= maxAttempts {
		return ActionFail
	}
	return ActionRetry
}

// JobConsumer trata as mensagens de video.process.
type JobConsumer struct {
	proc        JobProcessor
	pub         Publisher
	maxAttempts int
	timeout     time.Duration
	log         *slog.Logger
}

// NewJobConsumer cria o consumidor.
func NewJobConsumer(proc JobProcessor, pub Publisher, maxAttempts int, timeout time.Duration, log *slog.Logger) *JobConsumer {
	return &JobConsumer{proc: proc, pub: pub, maxAttempts: maxAttempts, timeout: timeout, log: log}
}

// Handle processa uma entrega. O ack só acontece depois do resultado estar publicado (at-least-once).
func (c *JobConsumer) Handle(d amqp.Delivery) {
	var job messaging.VideoUploaded
	if err := json.Unmarshal(d.Body, &job); err != nil || job.VideoID == "" || job.StorageKey == "" {
		c.log.Error("mensagem inválida enviada à DLQ", "error", err)
		processed.WithLabelValues("invalid").Inc()
		_ = d.Nack(false, false)
		return
	}
	attempt := messaging.AttemptFromHeaders(d.Headers) + 1
	log := c.log.With("video_id", job.VideoID, "attempt", attempt)

	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	inFlight.Inc()
	start := time.Now()
	res, err := c.proc.Process(ctx, job, attempt)
	inFlight.Dec()
	duration.Observe(time.Since(start).Seconds())

	if err == nil {
		log.Info("vídeo processado", "frames", res.FrameCount, "duration_ms", time.Since(start).Milliseconds())
		processed.WithLabelValues("success").Inc()
		_ = d.Ack(false)
		return
	}

	pubCtx, pubCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer pubCancel()

	switch Decide(err, attempt, c.maxAttempts) {
	case ActionRetry:
		log.Warn("falha no processamento; agendando nova tentativa", "error", err, "retry_in", messaging.RetryDelay.String())
		headers := amqp.Table{messaging.HeaderAttempt: int32(attempt)}
		if perr := c.pub.Publish(pubCtx, "", messaging.QueueProcessRetry, d.Body, headers); perr != nil {
			log.Error("falha ao agendar retry; devolvendo à fila", "error", perr)
			_ = d.Nack(false, true)
			return
		}
		processed.WithLabelValues("retry").Inc()
		_ = d.Ack(false)
	case ActionFail:
		log.Error("falha definitiva no processamento", "error", err)
		if ferr := c.proc.Fail(pubCtx, job, attempt, err); ferr != nil {
			log.Error("falha ao publicar FAILED; devolvendo à fila", "error", ferr)
			_ = d.Nack(false, true)
			return
		}
		processed.WithLabelValues("failed").Inc()
		_ = d.Ack(false)
	}
}
