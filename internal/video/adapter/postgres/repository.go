// Package postgres implementa o repositório de vídeos e o outbox em PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/usecase"
)

// Repository persiste vídeos e eventos de outbox.
type Repository struct{ db *pgxpool.Pool }

// NewRepository cria o repositório.
func NewRepository(db *pgxpool.Pool) *Repository { return &Repository{db: db} }

const selectVideo = `SELECT id::text, user_id::text, original_filename, storage_key, size_bytes, status,
	frame_count, COALESCE(zip_key, ''), COALESCE(error_message, ''), created_at, updated_at FROM videos`

// CreateWithOutbox grava vídeo e evento na mesma transação.
func (r *Repository) CreateWithOutbox(ctx context.Context, v domain.Video, evt usecase.OutboxEvent) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO videos (id, user_id, original_filename, storage_key, size_bytes, status, created_at, updated_at)
			 VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8)`,
			v.ID, v.UserID, v.OriginalFilename, v.StorageKey, v.SizeBytes, string(v.Status), v.CreatedAt, v.UpdatedAt,
		); err != nil {
			return fmt.Errorf("inserir vídeo: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO outbox (aggregate_id, routing_key, payload) VALUES ($1::uuid, $2, $3::jsonb)`,
			v.ID, evt.RoutingKey, string(evt.Payload),
		); err != nil {
			return fmt.Errorf("inserir outbox: %w", err)
		}
		return nil
	})
}

// ListByUser lista os 100 vídeos mais recentes do usuário.
func (r *Repository) ListByUser(ctx context.Context, userID string) ([]domain.Video, error) {
	rows, err := r.db.Query(ctx, selectVideo+` WHERE user_id = $1::uuid ORDER BY created_at DESC LIMIT 100`, userID)
	if err != nil {
		return nil, fmt.Errorf("listar vídeos: %w", err)
	}
	videos, err := pgx.CollectRows(rows, scanVideo)
	if err != nil {
		return nil, fmt.Errorf("listar vídeos: %w", err)
	}
	return videos, nil
}

// FindByID busca um vídeo pelo ID. Um ID que não é UUID não identifica
// nenhum vídeo, então resulta em ErrNotFound em vez de erro do banco.
func (r *Repository) FindByID(ctx context.Context, id string) (domain.Video, error) {
	if uuid.Validate(id) != nil {
		return domain.Video{}, domain.ErrNotFound
	}
	rows, err := r.db.Query(ctx, selectVideo+` WHERE id = $1::uuid`, id)
	if err != nil {
		return domain.Video{}, fmt.Errorf("buscar vídeo: %w", err)
	}
	v, err := pgx.CollectExactlyOneRow(rows, scanVideo)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Video{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Video{}, fmt.Errorf("buscar vídeo: %w", err)
	}
	return v, nil
}

// ApplyStatus atualiza o status somente se o vídeo ainda não estiver em status final
// (protege contra eventos duplicados ou fora de ordem).
func (r *Repository) ApplyStatus(ctx context.Context, u usecase.StatusUpdate) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`UPDATE videos SET
			status = $2,
			frame_count = CASE WHEN $3 > 0 THEN $3 ELSE frame_count END,
			zip_key = COALESCE(NULLIF($4, ''), zip_key),
			error_message = NULLIF($5, ''),
			updated_at = GREATEST(updated_at, $6)
		 WHERE id = $1::uuid AND status NOT IN ('DONE', 'FAILED')`,
		u.VideoID, string(u.Status), u.FrameCount, u.ZipKey, u.ErrorMessage, u.OccurredAt)
	if err != nil {
		return false, fmt.Errorf("atualizar status: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// RelayPending trava (SKIP LOCKED) um lote de eventos pendentes, publica e marca como enviados.
// SKIP LOCKED permite várias réplicas do video-service rodando o relay em paralelo sem duplicar trabalho.
func (r *Repository) RelayPending(ctx context.Context, limit int, publish usecase.PublishFunc) (int, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback após commit é no-op

	rows, err := tx.Query(ctx,
		`SELECT id, routing_key, payload::text FROM outbox
		 WHERE published_at IS NULL ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		return 0, err
	}
	type pending struct {
		id         int64
		routingKey string
		payload    string
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (pending, error) {
		var p pending
		err := row.Scan(&p.id, &p.routingKey, &p.payload)
		return p, err
	})
	if err != nil {
		return 0, err
	}

	published := 0
	var publishErr error
	for _, e := range events {
		if publishErr = publish(ctx, e.routingKey, []byte(e.payload)); publishErr != nil {
			break
		}
		if _, err := tx.Exec(ctx, `UPDATE outbox SET published_at = now() WHERE id = $1`, e.id); err != nil {
			return 0, err
		}
		published++
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return published, publishErr
}

func scanVideo(row pgx.CollectableRow) (domain.Video, error) {
	var v domain.Video
	var status string
	err := row.Scan(&v.ID, &v.UserID, &v.OriginalFilename, &v.StorageKey, &v.SizeBytes, &status,
		&v.FrameCount, &v.ZipKey, &v.ErrorMessage, &v.CreatedAt, &v.UpdatedAt)
	v.Status = domain.Status(status)
	return v, err
}
