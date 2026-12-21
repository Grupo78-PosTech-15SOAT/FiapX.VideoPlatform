package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/usecase"
)

type fakeService struct {
	registerErr error
	loginErr    error
}

func (f fakeService) Register(_ context.Context, in usecase.RegisterInput) (domain.User, error) {
	return domain.User{ID: "u1", Name: in.Name, Email: in.Email}, f.registerErr
}

func (f fakeService) Login(context.Context, string, string) (usecase.LoginOutput, error) {
	return usecase.LoginOutput{Token: "jwt", ExpiresAt: time.Unix(0, 0), User: domain.User{ID: "u1"}}, f.loginErr
}

func do(t *testing.T, svc AuthService, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil))).Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func TestRegisterStatusCodes(t *testing.T) {
	cases := []struct {
		name string
		err  error
		body string
		want int
	}{
		{"sucesso", nil, `{"name":"Ana","email":"a@b.com","password":"12345678"}`, http.StatusCreated},
		{"json inválido", nil, `{`, http.StatusBadRequest},
		{"validação", domain.ValidationError{Msg: "e-mail inválido"}, `{}`, http.StatusBadRequest},
		{"duplicado", domain.ErrEmailAlreadyUsed, `{}`, http.StatusConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, fakeService{registerErr: tc.err}, http.MethodPost, "/auth/register", tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, esperado %d (%s)", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

func TestLoginReturnsToken(t *testing.T) {
	rec := do(t, fakeService{}, http.MethodPost, "/auth/login", `{"email":"a@b.com","password":"12345678"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var resp loginResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.AccessToken != "jwt" || resp.TokenType != "Bearer" {
		t.Fatalf("resposta inesperada: %+v", resp)
	}
}

func TestLoginInvalidCredentials(t *testing.T) {
	rec := do(t, fakeService{loginErr: domain.ErrInvalidCredentials}, http.MethodPost, "/auth/login", `{}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}
