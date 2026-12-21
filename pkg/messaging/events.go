// Package messaging define a topologia RabbitMQ, os contratos de eventos e utilitários de publicação/consumo.
package messaging

import "time"

// Exchanges, routing keys e filas da plataforma.
const (
	ExchangeEvents = "video.events" // topic: eventos de domínio
	ExchangeDLX    = "video.dlx"    // fanout: mensagens rejeitadas (dead letter)

	RKVideoUploaded   = "video.uploaded"
	RKVideoProcessing = "video.processing"
	RKVideoDone       = "video.done"
	RKVideoFailed     = "video.failed"

	QueueProcess      = "video.process"       // worker: vídeos a processar
	QueueProcessRetry = "video.process.retry" // espera RetryDelay e volta para QueueProcess
	QueueStatus       = "video.status"        // video-service: atualizações de status
	QueueNotification = "notification.events" // notification-service: sucesso/erro
	QueueDLQ          = "video.dlq"           // mensagens inválidas para análise manual

	// QueueNotificationRetry espera RetryDelay e devolve a mensagem somente para QueueNotification.
	QueueNotificationRetry = "notification.events.retry"

	// RetryDelay é o tempo que uma mensagem aguarda na fila de retry antes de ser reprocessada.
	RetryDelay = 15 * time.Second

	// HeaderAttempt conta quantas tentativas de processamento já falharam.
	HeaderAttempt = "x-attempt"
)

// Status de processamento de um vídeo.
const (
	StatusPending    = "PENDING"
	StatusProcessing = "PROCESSING"
	StatusDone       = "DONE"
	StatusFailed     = "FAILED"
)

// VideoUploaded é publicado pelo video-service (via outbox) quando um vídeo é recebido.
type VideoUploaded struct {
	VideoID          string    `json:"video_id"`
	UserID           string    `json:"user_id"`
	UserEmail        string    `json:"user_email"`
	UserName         string    `json:"user_name"`
	OriginalFilename string    `json:"original_filename"`
	StorageKey       string    `json:"storage_key"`
	UploadedAt       time.Time `json:"uploaded_at"`
}

// VideoStatusChanged é publicado pelo worker a cada mudança de status.
type VideoStatusChanged struct {
	VideoID          string    `json:"video_id"`
	UserID           string    `json:"user_id"`
	UserEmail        string    `json:"user_email"`
	UserName         string    `json:"user_name"`
	OriginalFilename string    `json:"original_filename"`
	Status           string    `json:"status"`
	FrameCount       int       `json:"frame_count,omitempty"`
	ZipKey           string    `json:"zip_key,omitempty"`
	Error            string    `json:"error,omitempty"`
	Attempt          int       `json:"attempt,omitempty"`
	OccurredAt       time.Time `json:"occurred_at"`
}

// RoutingKeyForStatus devolve a routing key do evento correspondente ao status.
func RoutingKeyForStatus(status string) string {
	switch status {
	case StatusDone:
		return RKVideoDone
	case StatusFailed:
		return RKVideoFailed
	default:
		return RKVideoProcessing
	}
}
