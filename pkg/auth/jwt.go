// Package auth emite e valida tokens JWT compartilhados entre os serviços.
package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const issuer = "fiapx-auth"

// ErrInvalidToken indica token ausente, expirado ou com assinatura inválida.
var ErrInvalidToken = errors.New("token inválido")

// Claims são os dados do usuário autenticado transportados no token.
type Claims struct {
	UserID string
	Email  string
	Name   string
}

type tokenClaims struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	jwt.RegisteredClaims
}

// JWT emite e valida tokens HS256.
type JWT struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// NewJWT cria o emissor/validador com o segredo compartilhado e o tempo de vida do token.
func NewJWT(secret string, ttl time.Duration) (*JWT, error) {
	if len(secret) < 16 {
		return nil, errors.New("JWT_SECRET deve ter ao menos 16 caracteres")
	}
	return &JWT{secret: []byte(secret), ttl: ttl, now: time.Now}, nil
}

// Issue gera um token assinado para as claims informadas.
func (j *JWT) Issue(c Claims) (string, time.Time, error) {
	now := j.now()
	exp := now.Add(j.ttl)
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, tokenClaims{
		Email: c.Email,
		Name:  c.Name,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   c.UserID,
			Issuer:    issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	})
	signed, err := tok.SignedString(j.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("assinar token: %w", err)
	}
	return signed, exp, nil
}

// Validate verifica assinatura, emissor e expiração, devolvendo as claims.
func (j *JWT) Validate(token string) (Claims, error) {
	var tc tokenClaims
	_, err := jwt.ParseWithClaims(token, &tc, func(*jwt.Token) (any, error) { return j.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(j.now),
	)
	if err != nil || tc.Subject == "" {
		return Claims{}, ErrInvalidToken
	}
	return Claims{UserID: tc.Subject, Email: tc.Email, Name: tc.Name}, nil
}

type ctxKey struct{}

// WithClaims guarda as claims no contexto da requisição.
func WithClaims(ctx context.Context, c Claims) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// FromContext recupera as claims do contexto.
func FromContext(ctx context.Context) (Claims, bool) {
	c, ok := ctx.Value(ctxKey{}).(Claims)
	return c, ok
}
