-- =====================================================================
-- FIAP X - Criação dos bancos e usuários (database-per-service)
-- Executado automaticamente pelo contêiner do PostgreSQL na 1ª subida.
-- Em produção as senhas devem vir de um secret manager.
-- =====================================================================

CREATE ROLE auth_user  WITH LOGIN PASSWORD 'auth_pass';
CREATE ROLE video_user WITH LOGIN PASSWORD 'video_pass';

CREATE DATABASE auth_db  OWNER auth_user;
CREATE DATABASE video_db OWNER video_user;

REVOKE ALL ON DATABASE auth_db  FROM PUBLIC;
REVOKE ALL ON DATABASE video_db FROM PUBLIC;
