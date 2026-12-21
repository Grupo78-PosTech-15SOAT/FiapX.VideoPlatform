package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/auth"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

// Service orquestra os casos de uso de vídeos.
type Service struct {
	repo     Repository
	storage  Storage
	cache    Cache
	maxBytes int64
	newID    func() string
	now      func() time.Time
	log      *slog.Logger
}

// Options agrupa as dependências do Service.
type Options struct {
	Repo     Repository
	Storage  Storage
	Cache    Cache
	MaxBytes int64
	NewID    func() string
	Now      func() time.Time
	Log      *slog.Logger
}

// NewService cria o serviço de vídeos.
func NewService(o Options) *Service {
	return &Service{repo: o.Repo, storage: o.Storage, cache: o.Cache, maxBytes: o.MaxBytes, newID: o.NewID, now: o.Now, log: o.Log}
}

// Upload grava o vídeo no storage e registra o vídeo + evento VideoUploaded na mesma transação.
// A resposta é imediata (status PENDING); o processamento ocorre de forma assíncrona.
func (s *Service) Upload(ctx context.Context, user auth.Claims, filename string, content io.Reader) (domain.Video, error) {
	ext, contentType, err := domain.ValidateFilename(filename)
	if err != nil {
		return domain.Video{}, err
	}

	id := s.newID()
	key := fmt.Sprintf("videos/%s/%s%s", user.UserID, id, ext)
	limited := &limitedReader{r: content, remaining: s.maxBytes}

	size, err := s.storage.Put(ctx, key, limited, contentType)
	if limited.exceeded {
		s.compensate(key)
		return domain.Video{}, domain.ErrFileTooLarge
	}
	if err != nil {
		return domain.Video{}, fmt.Errorf("armazenar vídeo: %w", err)
	}
	if size == 0 {
		s.compensate(key)
		return domain.Video{}, domain.ErrEmptyFile
	}

	now := s.now()
	v := domain.Video{
		ID: id, UserID: user.UserID, OriginalFilename: filename, StorageKey: key,
		SizeBytes: size, Status: domain.StatusPending, CreatedAt: now, UpdatedAt: now,
	}
	payload, err := json.Marshal(messaging.VideoUploaded{
		VideoID: id, UserID: user.UserID, UserEmail: user.Email, UserName: user.Name,
		OriginalFilename: filename, StorageKey: key, UploadedAt: now,
	})
	if err != nil {
		return domain.Video{}, err
	}
	if err := s.repo.CreateWithOutbox(ctx, v, OutboxEvent{RoutingKey: messaging.RKVideoUploaded, Payload: payload}); err != nil {
		s.compensate(key)
		return domain.Video{}, fmt.Errorf("registrar vídeo: %w", err)
	}
	s.cache.Invalidate(ctx, user.UserID)
	return v, nil
}

// compensate remove o objeto órfão quando o registro do vídeo falha.
func (s *Service) compensate(key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.storage.Delete(ctx, key); err != nil {
		s.log.Warn("falha ao remover objeto órfão", "key", key, "error", err)
	}
}

// List devolve os vídeos do usuário (com cache).
func (s *Service) List(ctx context.Context, userID string) ([]domain.Video, error) {
	if videos, ok := s.cache.GetList(ctx, userID); ok {
		return videos, nil
	}
	videos, err := s.repo.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	s.cache.SetList(ctx, userID, videos)
	return videos, nil
}

// Get devolve um vídeo do usuário; vídeos de outros usuários são tratados como inexistentes.
func (s *Service) Get(ctx context.Context, userID, videoID string) (domain.Video, error) {
	v, err := s.repo.FindByID(ctx, videoID)
	if err != nil {
		return domain.Video{}, err
	}
	if v.UserID != userID {
		return domain.Video{}, domain.ErrNotFound
	}
	return v, nil
}

// Download abre o zip de frames de um vídeo já processado.
// Devolve ErrProcessingFailed se o processamento falhou e ErrNotReady se ainda não terminou.
func (s *Service) Download(ctx context.Context, userID, videoID string) (io.ReadCloser, domain.Video, error) {
	v, err := s.Get(ctx, userID, videoID)
	if err != nil {
		return nil, domain.Video{}, err
	}
	if v.Status == domain.StatusFailed {
		return nil, domain.Video{}, domain.ErrProcessingFailed
	}
	if v.Status != domain.StatusDone || v.ZipKey == "" {
		return nil, domain.Video{}, domain.ErrNotReady
	}
	rc, err := s.storage.Get(ctx, v.ZipKey)
	if err != nil {
		return nil, domain.Video{}, err
	}
	return rc, v, nil
}

// ApplyStatus aplica um evento de status vindo do worker e invalida o cache do usuário.
func (s *Service) ApplyStatus(ctx context.Context, evt messaging.VideoStatusChanged) error {
	status := domain.Status(evt.Status)
	if !status.Valid() || evt.VideoID == "" {
		return fmt.Errorf("%w: %+v", domain.ErrInvalidStatusEvent, evt)
	}
	updated, err := s.repo.ApplyStatus(ctx, StatusUpdate{
		VideoID: evt.VideoID, Status: status, FrameCount: evt.FrameCount,
		ZipKey: evt.ZipKey, ErrorMessage: evt.Error, OccurredAt: evt.OccurredAt,
	})
	if err != nil {
		return err
	}
	if updated {
		s.cache.Invalidate(ctx, evt.UserID)
	}
	return nil
}

// limitedReader interrompe a leitura quando o limite de bytes é ultrapassado.
type limitedReader struct {
	r         io.Reader
	remaining int64
	exceeded  bool
}

var errLimit = errors.New("limite de tamanho excedido")

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.remaining < 0 {
		l.exceeded = true
		return 0, errLimit
	}
	if int64(len(p)) > l.remaining+1 {
		p = p[:l.remaining+1]
	}
	n, err := l.r.Read(p)
	l.remaining -= int64(n)
	if l.remaining < 0 {
		l.exceeded = true
		return n, errLimit
	}
	return n, err
}
