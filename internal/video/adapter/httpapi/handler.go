// Package httpapi expõe os casos de uso de vídeos via HTTP.
package httpapi

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/auth"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/httpx"
)

// VideoService é o contrato dos casos de uso consumidos pelo handler.
type VideoService interface {
	Upload(ctx context.Context, user auth.Claims, filename string, content io.Reader) (domain.Video, error)
	List(ctx context.Context, userID string) ([]domain.Video, error)
	Get(ctx context.Context, userID, videoID string) (domain.Video, error)
	Download(ctx context.Context, userID, videoID string) (io.ReadCloser, domain.Video, error)
}

// Handler trata as rotas /videos.
type Handler struct {
	svc             VideoService
	maxRequestBytes int64
	publicBasePath  string
	log             *slog.Logger
}

// NewHandler cria o handler. publicBasePath é o prefixo exposto pelo gateway (ex.: "/api").
func NewHandler(svc VideoService, maxRequestBytes int64, publicBasePath string, log *slog.Logger) *Handler {
	return &Handler{svc: svc, maxRequestBytes: maxRequestBytes, publicBasePath: publicBasePath, log: log}
}

// Register registra as rotas protegidas no mux.
func (h *Handler) Register(mux *http.ServeMux, requireAuth httpx.Middleware) {
	mux.Handle("POST /videos", requireAuth(http.HandlerFunc(h.upload)))
	mux.Handle("GET /videos", requireAuth(http.HandlerFunc(h.list)))
	mux.Handle("GET /videos/{id}", requireAuth(http.HandlerFunc(h.get)))
	mux.Handle("GET /videos/{id}/download", requireAuth(http.HandlerFunc(h.download)))
}

type videoResponse struct {
	ID          string    `json:"id"`
	Filename    string    `json:"filename"`
	Status      string    `json:"status"`
	SizeBytes   int64     `json:"size_bytes"`
	FrameCount  int       `json:"frame_count"`
	Error       string    `json:"error,omitempty"`
	DownloadURL string    `json:"download_url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// rejectedResponse descreve um arquivo do upload que não foi aceito.
type rejectedResponse struct {
	Filename string `json:"filename"`
	Error    string `json:"error"`
}

// upload aceita um ou mais arquivos no campo "video" (multipart) e responde 202 com os vídeos criados.
// O corpo é lido em streaming direto para o storage, sem buffer em disco ou memória. Como as partes
// chegam uma a uma, não é possível validar tudo antes: cada arquivo é tratado de forma independente e,
// se ao menos um for aceito, a resposta 202 lista também os recusados em "rejected". Se nenhum for
// aceito, responde com o erro do primeiro arquivo recusado (400/413), como em um upload simples.
func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, h.maxRequestBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "envie os vídeos como multipart/form-data no campo 'video'")
		return
	}

	created := []videoResponse{}
	var rejected []rejectedResponse
	var firstErr error
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// Corpo truncado, malformado ou acima do limite: não há como ler as partes seguintes.
			firstErr = cmp.Or(firstErr, err)
			rejected = append(rejected, rejectedResponse{Error: h.interruptedMessage(err)})
			break
		}
		if part.FormName() != "video" || part.FileName() == "" {
			part.Close()
			continue
		}
		name := part.FileName()
		// uploadPart fecha a parte, o que descarta o restante dela e permite ler a próxima.
		v, err := h.uploadPart(r.Context(), user, part)
		if err != nil {
			_, msg := h.errorStatus(err)
			firstErr = cmp.Or(firstErr, fmt.Errorf("%s: %w", name, err))
			rejected = append(rejected, rejectedResponse{Filename: name, Error: msg})
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				rejected = append(rejected, rejectedResponse{Error: h.interruptedMessage(err)})
				break
			}
			continue
		}
		created = append(created, h.toResponse(v))
	}
	if len(created) == 0 {
		if firstErr != nil {
			h.writeError(w, firstErr)
			return
		}
		httpx.Error(w, http.StatusBadRequest, "nenhum arquivo enviado no campo 'video'")
		return
	}
	resp := map[string]any{"videos": created}
	if len(rejected) > 0 {
		resp["rejected"] = rejected
	}
	httpx.JSON(w, http.StatusAccepted, resp)
}

// interruptedMessage explica por que os arquivos restantes da requisição não foram lidos.
func (h *Handler) interruptedMessage(err error) string {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return "a requisição excedeu o tamanho máximo permitido; os arquivos restantes não foram recebidos"
	}
	return "a requisição foi interrompida; os arquivos restantes não foram recebidos"
}

func (h *Handler) uploadPart(ctx context.Context, user auth.Claims, part *multipart.Part) (domain.Video, error) {
	defer part.Close()
	return h.svc.Upload(ctx, user, part.FileName(), part)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	videos, err := h.svc.List(r.Context(), user.UserID)
	if err != nil {
		h.writeError(w, err)
		return
	}
	out := make([]videoResponse, 0, len(videos))
	for _, v := range videos {
		out = append(out, h.toResponse(v))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"videos": out, "total": len(out)})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	v, err := h.svc.Get(r.Context(), user.UserID, r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, h.toResponse(v))
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.FromContext(r.Context())
	rc, v, err := h.svc.Download(r.Context(), user.UserID, r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", v.ZipFilename()))
	if _, err := io.Copy(w, rc); err != nil {
		h.log.Warn("download interrompido", "video_id", v.ID, "error", err)
	}
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	status, msg := h.errorStatus(err)
	httpx.Error(w, status, msg)
}

// errorStatus traduz um erro de negócio no status HTTP e na mensagem exposta ao cliente.
func (h *Handler) errorStatus(err error) (int, string) {
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxErr), errors.Is(err, domain.ErrFileTooLarge):
		return http.StatusRequestEntityTooLarge, domain.ErrFileTooLarge.Error()
	case errors.Is(err, domain.ErrUnsupportedFormat), errors.Is(err, domain.ErrEmptyFile):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, domain.ErrNotFound.Error()
	case errors.Is(err, domain.ErrNotReady):
		return http.StatusConflict, domain.ErrNotReady.Error()
	case errors.Is(err, domain.ErrProcessingFailed):
		return http.StatusConflict, domain.ErrProcessingFailed.Error()
	default:
		h.log.Error("erro inesperado", "error", err)
		return http.StatusInternalServerError, "erro interno"
	}
}

func (h *Handler) toResponse(v domain.Video) videoResponse {
	resp := videoResponse{
		ID: v.ID, Filename: v.OriginalFilename, Status: string(v.Status), SizeBytes: v.SizeBytes,
		FrameCount: v.FrameCount, Error: v.ErrorMessage, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.Status == domain.StatusDone {
		resp.DownloadURL = fmt.Sprintf("%s/videos/%s/download", h.publicBasePath, v.ID)
	}
	return resp
}
