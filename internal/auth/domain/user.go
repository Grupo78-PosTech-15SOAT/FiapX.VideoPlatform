// Package domain contém as entidades e erros de negócio do contexto de autenticação.
package domain

import (
	"errors"
	"time"
)

// User é um usuário cadastrado na plataforma.
type User struct {
	ID           string
	Name         string
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}

// Erros de negócio do contexto de autenticação.
var (
	ErrEmailAlreadyUsed   = errors.New("e-mail já cadastrado")
	ErrInvalidCredentials = errors.New("e-mail ou senha inválidos")
	ErrUserNotFound       = errors.New("usuário não encontrado")
)

// ValidationError indica dados de entrada inválidos.
type ValidationError struct{ Msg string }

func (e ValidationError) Error() string { return e.Msg }
