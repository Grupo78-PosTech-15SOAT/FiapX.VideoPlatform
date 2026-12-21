// Package postgres implementa o repositório de usuários em PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/domain"
)

const uniqueViolation = "23505"

// UserRepository persiste usuários na tabela users.
type UserRepository struct{ db *pgxpool.Pool }

// NewUserRepository cria o repositório.
func NewUserRepository(db *pgxpool.Pool) *UserRepository { return &UserRepository{db: db} }

// Create insere o usuário; e-mail duplicado vira domain.ErrEmailAlreadyUsed.
func (r *UserRepository) Create(ctx context.Context, u domain.User) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO users (id, name, email, password_hash, created_at) VALUES ($1::uuid, $2, $3, $4, $5)`,
		u.ID, u.Name, u.Email, u.PasswordHash, u.CreatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return domain.ErrEmailAlreadyUsed
	}
	if err != nil {
		return fmt.Errorf("inserir usuário: %w", err)
	}
	return nil
}

// FindByEmail busca o usuário pelo e-mail (já normalizado).
func (r *UserRepository) FindByEmail(ctx context.Context, email string) (domain.User, error) {
	var u domain.User
	err := r.db.QueryRow(ctx,
		`SELECT id::text, name, email, password_hash, created_at FROM users WHERE email = $1`, email,
	).Scan(&u.ID, &u.Name, &u.Email, &u.PasswordHash, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrUserNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("buscar usuário: %w", err)
	}
	return u, nil
}
