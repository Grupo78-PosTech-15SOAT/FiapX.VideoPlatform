// Package usecase implementa os casos de uso de cadastro e login.
package usecase

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/auth"
)

// UserRepository persiste usuários.
type UserRepository interface {
	Create(ctx context.Context, u domain.User) error
	FindByEmail(ctx context.Context, email string) (domain.User, error)
}

// PasswordHasher gera e compara hashes de senha.
type PasswordHasher interface {
	Hash(plain string) (string, error)
	Compare(hash, plain string) error
}

// TokenIssuer emite tokens de acesso.
type TokenIssuer interface {
	Issue(c auth.Claims) (string, time.Time, error)
}

// Service orquestra cadastro e autenticação de usuários.
type Service struct {
	users  UserRepository
	hasher PasswordHasher
	tokens TokenIssuer
	newID  func() string
	now    func() time.Time
}

// NewService cria o serviço de autenticação.
func NewService(users UserRepository, hasher PasswordHasher, tokens TokenIssuer, newID func() string, now func() time.Time) *Service {
	return &Service{users: users, hasher: hasher, tokens: tokens, newID: newID, now: now}
}

// RegisterInput são os dados de cadastro.
type RegisterInput struct {
	Name     string
	Email    string
	Password string
}

// Register valida os dados, gera o hash da senha e cria o usuário.
func (s *Service) Register(ctx context.Context, in RegisterInput) (domain.User, error) {
	name := strings.TrimSpace(in.Name)
	email := normalizeEmail(in.Email)
	switch {
	case name == "":
		return domain.User{}, domain.ValidationError{Msg: "nome é obrigatório"}
	case !validEmail(email):
		return domain.User{}, domain.ValidationError{Msg: "e-mail inválido"}
	case utf8.RuneCountInString(in.Password) < 8:
		return domain.User{}, domain.ValidationError{Msg: "a senha deve ter ao menos 8 caracteres"}
	case len(in.Password) > 72:
		return domain.User{}, domain.ValidationError{Msg: "a senha deve ter no máximo 72 bytes"}
	}

	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return domain.User{}, err
	}
	u := domain.User{ID: s.newID(), Name: name, Email: email, PasswordHash: hash, CreatedAt: s.now()}
	if err := s.users.Create(ctx, u); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// LoginOutput é o resultado de uma autenticação bem-sucedida.
type LoginOutput struct {
	Token     string
	ExpiresAt time.Time
	User      domain.User
}

// Login confere as credenciais e emite um JWT.
func (s *Service) Login(ctx context.Context, email, password string) (LoginOutput, error) {
	u, err := s.users.FindByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, domain.ErrUserNotFound) {
		return LoginOutput{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return LoginOutput{}, err
	}
	if err := s.hasher.Compare(u.PasswordHash, password); err != nil {
		return LoginOutput{}, domain.ErrInvalidCredentials
	}
	token, exp, err := s.tokens.Issue(auth.Claims{UserID: u.ID, Email: u.Email, Name: u.Name})
	if err != nil {
		return LoginOutput{}, err
	}
	return LoginOutput{Token: token, ExpiresAt: exp, User: u}, nil
}

func normalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

func validEmail(e string) bool {
	addr, err := mail.ParseAddress(e)
	return err == nil && addr.Address == e
}
