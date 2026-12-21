-- =====================================================================
-- auth_db: usuários da plataforma (pertence ao auth-service)
-- =====================================================================
\connect auth_db
SET ROLE auth_user;

CREATE TABLE IF NOT EXISTS users (
    id            UUID         PRIMARY KEY,
    name          VARCHAR(120) NOT NULL,
    email         VARCHAR(254) NOT NULL,
    password_hash VARCHAR(100) NOT NULL,          -- bcrypt
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT users_email_uk UNIQUE (email)
);

RESET ROLE;
