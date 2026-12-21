// Package usecase implementa o processamento de um vídeo: download, extração de frames, zip e upload.
package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

// ErrInvalidVideo indica falha permanente: o arquivo não é um vídeo válido (não adianta tentar de novo).
var ErrInvalidVideo = errors.New("vídeo inválido")

// Storage baixa e envia arquivos do object storage.
type Storage interface {
	Download(ctx context.Context, key, destPath string) error
	Upload(ctx context.Context, key, srcPath, contentType string) error
}

// FrameExtractor extrai frames de um vídeo para um diretório, devolvendo os arquivos gerados.
type FrameExtractor interface {
	Extract(ctx context.Context, videoPath, outDir string) ([]string, error)
}

// Archiver compacta arquivos em um zip.
type Archiver interface {
	Archive(files []string, destPath string) error
}

// StatusPublisher publica mudanças de status do vídeo.
type StatusPublisher interface {
	PublishStatus(ctx context.Context, evt messaging.VideoStatusChanged) error
}

// Processor executa o pipeline de processamento. É stateless: várias instâncias podem rodar em paralelo.
type Processor struct {
	storage   Storage
	extractor FrameExtractor
	archiver  Archiver
	publisher StatusPublisher
	workDir   string
	now       func() time.Time
	log       *slog.Logger
}

// NewProcessor cria o processador.
func NewProcessor(storage Storage, extractor FrameExtractor, archiver Archiver, publisher StatusPublisher, workDir string, now func() time.Time, log *slog.Logger) *Processor {
	return &Processor{storage: storage, extractor: extractor, archiver: archiver, publisher: publisher, workDir: workDir, now: now, log: log}
}

// Result é o resultado de um processamento bem-sucedido.
type Result struct {
	FrameCount int
	ZipKey     string
}

// Process processa o vídeo do job. É idempotente: reprocessar sobrescreve o mesmo zip.
func (p *Processor) Process(ctx context.Context, job messaging.VideoUploaded, attempt int) (Result, error) {
	if err := p.publish(ctx, job, messaging.StatusProcessing, attempt, func(*messaging.VideoStatusChanged) {}); err != nil {
		return Result{}, err
	}

	if err := os.MkdirAll(p.workDir, 0o755); err != nil {
		return Result{}, err
	}
	dir, err := os.MkdirTemp(p.workDir, "job-"+job.VideoID+"-")
	if err != nil {
		return Result{}, fmt.Errorf("criar diretório temporário: %w", err)
	}
	defer os.RemoveAll(dir)

	videoPath := filepath.Join(dir, "input"+filepath.Ext(job.StorageKey))
	if err := p.storage.Download(ctx, job.StorageKey, videoPath); err != nil {
		return Result{}, err
	}

	framesDir := filepath.Join(dir, "frames")
	if err := os.MkdirAll(framesDir, 0o755); err != nil {
		return Result{}, err
	}
	frames, err := p.extractor.Extract(ctx, videoPath, framesDir)
	if err != nil {
		return Result{}, err
	}
	if len(frames) == 0 {
		return Result{}, fmt.Errorf("%w: nenhum frame extraído", ErrInvalidVideo)
	}

	zipPath := filepath.Join(dir, "frames.zip")
	if err := p.archiver.Archive(frames, zipPath); err != nil {
		return Result{}, fmt.Errorf("criar zip: %w", err)
	}
	zipKey := fmt.Sprintf("zips/%s/%s.zip", job.UserID, job.VideoID)
	if err := p.storage.Upload(ctx, zipKey, zipPath, "application/zip"); err != nil {
		return Result{}, err
	}

	res := Result{FrameCount: len(frames), ZipKey: zipKey}
	err = p.publish(ctx, job, messaging.StatusDone, attempt, func(e *messaging.VideoStatusChanged) {
		e.FrameCount, e.ZipKey = res.FrameCount, res.ZipKey
	})
	return res, err
}

// Fail publica o status FAILED com uma mensagem amigável ao usuário.
func (p *Processor) Fail(ctx context.Context, job messaging.VideoUploaded, attempt int, cause error) error {
	return p.publish(ctx, job, messaging.StatusFailed, attempt, func(e *messaging.VideoStatusChanged) {
		e.Error = UserMessage(cause)
	})
}

// UserMessage traduz o erro técnico em uma mensagem exibível ao usuário.
func UserMessage(err error) string {
	if errors.Is(err, ErrInvalidVideo) {
		return "Não foi possível extrair frames do vídeo. Verifique se o arquivo é um vídeo válido."
	}
	return "Erro interno ao processar o vídeo. Tente enviar novamente mais tarde."
}

// IsPermanent indica se o erro não deve ser retentado.
func IsPermanent(err error) bool { return errors.Is(err, ErrInvalidVideo) }

func (p *Processor) publish(ctx context.Context, job messaging.VideoUploaded, status string, attempt int, fill func(*messaging.VideoStatusChanged)) error {
	evt := messaging.VideoStatusChanged{
		VideoID: job.VideoID, UserID: job.UserID, UserEmail: job.UserEmail, UserName: job.UserName,
		OriginalFilename: job.OriginalFilename, Status: status, Attempt: attempt, OccurredAt: p.now(),
	}
	fill(&evt)
	if err := p.publisher.PublishStatus(ctx, evt); err != nil {
		return fmt.Errorf("publicar status %s: %w", status, err)
	}
	return nil
}
