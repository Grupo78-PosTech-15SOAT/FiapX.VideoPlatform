package httpx

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/auth"
)

type fakeValidator struct{}

func (fakeValidator) Validate(token string) (auth.Claims, error) {
	if token == "valid" {
		return auth.Claims{UserID: "u1"}, nil
	}
	return auth.Claims{}, errors.New("inválido")
}

func TestRequireAuth(t *testing.T) {
	var seen string
	h := RequireAuth(fakeValidator{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _ := auth.FromContext(r.Context())
		seen = c.UserID
	}))

	cases := []struct {
		name, header string
		want         int
	}{
		{"sem cabeçalho", "", http.StatusUnauthorized},
		{"esquema errado", "Basic abc", http.StatusUnauthorized},
		{"token inválido", "Bearer nope", http.StatusUnauthorized},
		{"token válido", "Bearer valid", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seen = ""
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, esperado %d", rec.Code, tc.want)
			}
			if tc.want == http.StatusOK && seen != "u1" {
				t.Fatalf("claims não injetadas no contexto")
			}
		})
	}
}

func TestRecoverConvertsPanicTo500(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := Recover(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
}
