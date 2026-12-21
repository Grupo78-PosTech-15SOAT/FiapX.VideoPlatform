// Package httpapi expõe os casos de uso de autenticação via HTTP.
package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/auth/usecase"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/httpx"
)

// AuthService é o contrato dos casos de uso consumidos pelo handler.
type AuthService interface {
	Register(ctx context.Context, in usecase.RegisterInput) (domain.User, error)
	Login(ctx context.Context, email, password string) (usecase.LoginOutput, error)
}

// Handler trata as rotas /auth/*.
type Handler struct {
	svc AuthService
	log *slog.Logger
}

// NewHandler cria o handler.
func NewHandler(svc AuthService, log *slog.Logger) *Handler { return &Handler{svc: svc, log: log} }

// Register registra as rotas no mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/register", h.register)
	mux.HandleFunc("POST /auth/login", h.login)
}

type registerRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	u, err := h.svc.Register(r.Context(), usecase.RegisterInput{Name: req.Name, Email: req.Email, Password: req.Password})
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, toUserResponse(u))
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginResponse struct {
	AccessToken string       `json:"access_token"`
	TokenType   string       `json:"token_type"`
	ExpiresAt   time.Time    `json:"expires_at"`
	User        userResponse `json:"user"`
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	out, err := h.svc.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, loginResponse{AccessToken: out.Token, TokenType: "Bearer", ExpiresAt: out.ExpiresAt, User: toUserResponse(out.User)})
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	var vErr domain.ValidationError
	switch {
	case errors.As(err, &vErr):
		httpx.Error(w, http.StatusBadRequest, vErr.Msg)
	case errors.Is(err, domain.ErrEmailAlreadyUsed):
		httpx.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, domain.ErrInvalidCredentials):
		httpx.Error(w, http.StatusUnauthorized, err.Error())
	default:
		h.log.Error("erro inesperado", "error", err)
		httpx.Error(w, http.StatusInternalServerError, "erro interno")
	}
}

func toUserResponse(u domain.User) userResponse {
	return userResponse{ID: u.ID, Name: u.Name, Email: u.Email, CreatedAt: u.CreatedAt}
}
