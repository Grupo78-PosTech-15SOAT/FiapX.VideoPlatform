package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

const secret = "0123456789abcdef0123456789abcdef"

func TestIssueAndValidate(t *testing.T) {
	j, err := NewJWT(secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	token, exp, err := j.Issue(Claims{UserID: "u1", Email: "a@b.com", Name: "Ana"})
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) <= 0 {
		t.Fatalf("expiração deveria estar no futuro: %v", exp)
	}
	got, err := j.Validate(token)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Claims{UserID: "u1", Email: "a@b.com", Name: "Ana"}) {
		t.Fatalf("claims inesperadas: %+v", got)
	}
}

func TestValidateRejectsExpiredToken(t *testing.T) {
	j, _ := NewJWT(secret, time.Minute)
	j.now = func() time.Time { return time.Now().Add(-time.Hour) }
	token, _, _ := j.Issue(Claims{UserID: "u1"})
	j.now = time.Now
	if _, err := j.Validate(token); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("esperava ErrInvalidToken, veio %v", err)
	}
}

func TestValidateRejectsOtherSecret(t *testing.T) {
	a, _ := NewJWT(secret, time.Hour)
	b, _ := NewJWT("ffffffffffffffffffffffffffffffff", time.Hour)
	token, _, _ := a.Issue(Claims{UserID: "u1"})
	if _, err := b.Validate(token); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("esperava ErrInvalidToken, veio %v", err)
	}
	if _, err := a.Validate("lixo"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("esperava ErrInvalidToken para token malformado, veio %v", err)
	}
}

func TestNewJWTRequiresStrongSecret(t *testing.T) {
	if _, err := NewJWT("curto", time.Hour); err == nil {
		t.Fatal("esperava erro para segredo curto")
	}
}

func TestClaimsContext(t *testing.T) {
	ctx := WithClaims(context.Background(), Claims{UserID: "u1"})
	c, ok := FromContext(ctx)
	if !ok || c.UserID != "u1" {
		t.Fatalf("claims não recuperadas: %+v %v", c, ok)
	}
	if _, ok := FromContext(context.Background()); ok {
		t.Fatal("contexto vazio não deveria ter claims")
	}
}
