// Package storage implementa o armazenamento de objetos (vídeos e zips) em MinIO/S3.
package storage

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// uploadPartSize limita o buffer de cada upload em streaming. Sem ele, o minio-go aloca ~537 MiB por
// upload de tamanho desconhecido. Com 16 MiB e até 10.000 partes, o limite é de ~156 GiB por arquivo.
const uploadPartSize = 16 << 20

// Config são os parâmetros de conexão com o MinIO/S3.
type Config struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	UseSSL    bool
}

// MinIO é um cliente de object storage compatível com S3.
type MinIO struct {
	client *minio.Client
	bucket string
}

// NewMinIO cria o cliente e garante que o bucket exista (aguardando o MinIO subir).
func NewMinIO(ctx context.Context, cfg Config, log *slog.Logger) (*MinIO, error) {
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("criar cliente MinIO: %w", err)
	}
	s := &MinIO{client: client, bucket: cfg.Bucket}
	for attempt := 1; attempt <= 30; attempt++ {
		if err = s.ensureBucket(ctx); err == nil {
			return s, nil
		}
		log.Warn("aguardando MinIO", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil, fmt.Errorf("MinIO indisponível: %w", err)
}

func (s *MinIO) ensureBucket(ctx context.Context) error {
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil || exists {
		return err
	}
	err = s.client.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{})
	if err != nil {
		if resp := minio.ToErrorResponse(err); resp.Code == "BucketAlreadyOwnedByYou" {
			return nil
		}
	}
	return err
}

// Put grava o conteúdo em streaming (tamanho desconhecido) e devolve o total de bytes gravados.
func (s *MinIO) Put(ctx context.Context, key string, r io.Reader, contentType string) (int64, error) {
	info, err := s.client.PutObject(ctx, s.bucket, key, r, -1, minio.PutObjectOptions{ContentType: contentType, PartSize: uploadPartSize})
	if err != nil {
		return 0, fmt.Errorf("gravar %s: %w", key, err)
	}
	return info.Size, nil
}

// Get abre o objeto para leitura em streaming.
func (s *MinIO) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("ler %s: %w", key, err)
	}
	if _, err := obj.Stat(); err != nil {
		obj.Close()
		return nil, fmt.Errorf("ler %s: %w", key, err)
	}
	return obj, nil
}

// Delete remove o objeto (usado como compensação em falhas).
func (s *MinIO) Delete(ctx context.Context, key string) error {
	return s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
}

// Download copia o objeto para um arquivo local.
func (s *MinIO) Download(ctx context.Context, key, destPath string) error {
	if err := s.client.FGetObject(ctx, s.bucket, key, destPath, minio.GetObjectOptions{}); err != nil {
		return fmt.Errorf("baixar %s: %w", key, err)
	}
	return nil
}

// Upload envia um arquivo local para o bucket.
func (s *MinIO) Upload(ctx context.Context, key, srcPath, contentType string) error {
	if _, err := s.client.FPutObject(ctx, s.bucket, key, srcPath, minio.PutObjectOptions{ContentType: contentType}); err != nil {
		return fmt.Errorf("enviar %s: %w", key, err)
	}
	return nil
}
