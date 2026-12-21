package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/auth"
)

type memRepo struct{ users map[string]domain.User }

func (m *memRepo) Create(_ context.Context, u domain.User) error {
	if _, ok := m.users[u.Email]; ok {
		return domain.ErrEmailAlreadyUsed
	}
	m.users[u.Email] = u
	return nil
}

func (m *memRepo) FindByEmail(_ context.Context, email string) (domain.User, error) {
	u, ok := m.users[email]
	if !ok {
		return domain.User{}, domain.ErrUserNotFound
	}
	return u, nil
}

type plainHasher struct{}

func (plainHasher) Hash(p string) (string, error) { return "hash:" + p, nil }
func (plainHasher) Compare(h, p string) error {
	if h != "hash:"+p {
		return errors.New("mismatch")
	}
	return nil
}

type fakeIssuer struct{ last auth.Claims }

func (f *fakeIssuer) Issue(c auth.Claims) (string, time.Time, error) {
	f.last = c
	return "token-" + c.UserID, time.Unix(100, 0), nil
}

func newService() (*Service, *memRepo, *fakeIssuer) {
	repo := &memRepo{users: map[string]domain.User{}}
	issuer := &fakeIssuer{}
	svc := NewService(repo, plainHasher{}, issuer, func() string { return "id-1" }, func() time.Time { return time.Unix(0, 0) })
	return svc, repo, issuer
}

func TestRegisterNormalizesAndHashes(t *testing.T) {
	svc, repo, _ := newService()
	u, err := svc.Register(context.Background(), RegisterInput{Name: " Ana ", Email: " Ana@Example.COM ", Password: "12345678"})
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "ana@example.com" || u.Name != "Ana" || u.ID != "id-1" {
		t.Fatalf("usuário inesperado: %+v", u)
	}
	if repo.users["ana@example.com"].PasswordHash != "hash:12345678" {
		t.Fatal("senha deveria ser persistida apenas como hash")
	}
}

func TestRegisterValidation(t *testing.T) {
	svc, _, _ := newService()
	cases := []RegisterInput{
		{Name: "", Email: "a@b.com", Password: "12345678"},
		{Name: "Ana", Email: "nao-e-email", Password: "12345678"},
		{Name: "Ana", Email: "a@b.com", Password: "curta"},
	}
	for _, in := range cases {
		var vErr domain.ValidationError
		if _, err := svc.Register(context.Background(), in); !errors.As(err, &vErr) {
			t.Errorf("Register(%+v): esperava ValidationError, veio %v", in, err)
		}
	}
}

func TestRegisterDuplicateEmail(t *testing.T) {
	svc, _, _ := newService()
	in := RegisterInput{Name: "Ana", Email: "a@b.com", Password: "12345678"}
	if _, err := svc.Register(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(context.Background(), in); !errors.Is(err, domain.ErrEmailAlreadyUsed) {
		t.Fatalf("esperava ErrEmailAlreadyUsed, veio %v", err)
	}
}

func TestLogin(t *testing.T) {
	svc, _, issuer := newService()
	_, _ = svc.Register(context.Background(), RegisterInput{Name: "Ana", Email: "a@b.com", Password: "12345678"})

	out, err := svc.Login(context.Background(), "A@B.com", "12345678")
	if err != nil {
		t.Fatal(err)
	}
	if out.Token != "token-id-1" || issuer.last.Email != "a@b.com" || issuer.last.Name != "Ana" {
		t.Fatalf("login inesperado: %+v / %+v", out, issuer.last)
	}

	if _, err := svc.Login(context.Background(), "a@b.com", "errada!!"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("senha errada: esperava ErrInvalidCredentials, veio %v", err)
	}
	if _, err := svc.Login(context.Background(), "x@y.com", "12345678"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("usuário inexistente: esperava ErrInvalidCredentials, veio %v", err)
	}
}
