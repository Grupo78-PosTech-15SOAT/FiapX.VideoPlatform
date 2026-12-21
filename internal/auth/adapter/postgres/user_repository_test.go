package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/testinfra"
)

// Teste de integração: PostgreSQL real com o schema de db/init.
func TestUserRepositoryIntegration(t *testing.T) {
	repo := NewUserRepository(testinfra.Postgres(t, "auth_db", "auth_user", "auth_pass"))
	ctx := context.Background()

	u := domain.User{
		ID: uuid.NewString(), Name: "Ana", Email: "ana@fiapx.com",
		PasswordHash: "$2a$10$hash", CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}

	t.Run("cria e busca por e-mail", func(t *testing.T) {
		if err := repo.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		got, err := repo.FindByEmail(ctx, "ana@fiapx.com")
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != u.ID || got.Name != u.Name || got.PasswordHash != u.PasswordHash || !got.CreatedAt.Equal(u.CreatedAt) {
			t.Fatalf("usuário divergente: %+v != %+v", got, u)
		}
	})

	t.Run("e-mail duplicado viola a constraint única", func(t *testing.T) {
		dup := u
		dup.ID = uuid.NewString()
		if err := repo.Create(ctx, dup); !errors.Is(err, domain.ErrEmailAlreadyUsed) {
			t.Fatalf("esperava ErrEmailAlreadyUsed, veio %v", err)
		}
	})

	t.Run("e-mail inexistente", func(t *testing.T) {
		if _, err := repo.FindByEmail(ctx, "ninguem@fiapx.com"); !errors.Is(err, domain.ErrUserNotFound) {
			t.Fatalf("esperava ErrUserNotFound, veio %v", err)
		}
	})
}
