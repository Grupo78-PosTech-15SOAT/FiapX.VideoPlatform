// Package usecase implementa os casos de uso de upload, consulta, download e atualização de status.
package usecase

import (
	"context"
	"io"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
)

// OutboxEvent é um evento gravado na mesma transação do vídeo e publicado depois pelo relay.
type OutboxEvent struct {
	RoutingKey string
	Payload    []byte
}

// StatusUpdate é uma mudança de status recebida do worker.
type StatusUpdate struct {
	VideoID      string
	Status       domain.Status
	FrameCount   int
	ZipKey       string
	ErrorMessage string
	OccurredAt   time.Time
}

// Repository persiste vídeos.
type Repository interface {
	// CreateWithOutbox grava o vídeo e o evento de forma atômica (Transactional Outbox).
	CreateWithOutbox(ctx context.Context, v domain.Video, evt OutboxEvent) error
	ListByUser(ctx context.Context, userID string) ([]domain.Video, error)
	FindByID(ctx context.Context, id string) (domain.Video, error)
	// ApplyStatus aplica a mudança se o vídeo ainda não estiver em status final; retorna se alterou.
	ApplyStatus(ctx context.Context, upd StatusUpdate) (bool, error)
}

// Storage armazena os arquivos de vídeo e zip.
type Storage interface {
	Put(ctx context.Context, key string, r io.Reader, contentType string) (int64, error)
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// Cache guarda a listagem de vídeos por usuário (cache-aside).
type Cache interface {
	GetList(ctx context.Context, userID string) ([]domain.Video, bool)
	SetList(ctx context.Context, userID string, videos []domain.Video)
	Invalidate(ctx context.Context, userID string)
}
