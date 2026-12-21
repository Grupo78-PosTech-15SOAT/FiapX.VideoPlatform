-- =====================================================================
-- video_db: vídeos e outbox de eventos (pertence ao video-service)
-- =====================================================================
\connect video_db
SET ROLE video_user;

CREATE TABLE IF NOT EXISTS videos (
    id                UUID         PRIMARY KEY,
    user_id           UUID         NOT NULL,          -- referência lógica a auth_db.users (outro serviço)
    original_filename VARCHAR(255) NOT NULL,
    storage_key       VARCHAR(512) NOT NULL,          -- objeto do vídeo no MinIO/S3
    size_bytes        BIGINT       NOT NULL DEFAULT 0,
    status            VARCHAR(20)  NOT NULL DEFAULT 'PENDING',
    frame_count       INTEGER      NOT NULL DEFAULT 0,
    zip_key           VARCHAR(512),                   -- objeto do zip gerado
    error_message     TEXT,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT videos_status_ck CHECK (status IN ('PENDING', 'PROCESSING', 'DONE', 'FAILED'))
);

-- Listagem de status por usuário (mais recentes primeiro).
CREATE INDEX IF NOT EXISTS videos_user_created_idx ON videos (user_id, created_at DESC);

-- Transactional Outbox: eventos gravados na mesma transação do vídeo e publicados pelo relay.
CREATE TABLE IF NOT EXISTS outbox (
    id            BIGSERIAL    PRIMARY KEY,
    aggregate_id  UUID         NOT NULL,
    routing_key   VARCHAR(100) NOT NULL,
    payload       JSONB        NOT NULL,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT now(),
    published_at  TIMESTAMPTZ
);

-- Índice parcial: o relay só consulta eventos ainda não publicados.
CREATE INDEX IF NOT EXISTS outbox_pending_idx ON outbox (id) WHERE published_at IS NULL;

RESET ROLE;
