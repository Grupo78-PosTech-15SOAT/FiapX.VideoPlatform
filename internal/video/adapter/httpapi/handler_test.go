package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/auth"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/httpx"
)

type fakeService struct {
	uploaded []string
	videos   []domain.Video
}

func (f *fakeService) Upload(_ context.Context, _ auth.Claims, filename string, content io.Reader) (domain.Video, error) {
	if _, _, err := domain.ValidateFilename(filename); err != nil {
		return domain.Video{}, err
	}
	_, _ = io.Copy(io.Discard, content)
	f.uploaded = append(f.uploaded, filename)
	return domain.Video{ID: "v" + filename, OriginalFilename: filename, Status: domain.StatusPending}, nil
}

func (f *fakeService) List(context.Context, string) ([]domain.Video, error) { return f.videos, nil }

func (f *fakeService) Get(_ context.Context, _, id string) (domain.Video, error) {
	for _, v := range f.videos {
		if v.ID == id {
			return v, nil
		}
	}
	return domain.Video{}, domain.ErrNotFound
}

func (f *fakeService) Download(ctx context.Context, userID, id string) (io.ReadCloser, domain.Video, error) {
	v, err := f.Get(ctx, userID, id)
	if err != nil {
		return nil, v, err
	}
	if v.Status != domain.StatusDone {
		return nil, v, domain.ErrNotReady
	}
	return io.NopCloser(strings.NewReader("ZIP")), v, nil
}

type passAuth struct{}

func (passAuth) Validate(string) (auth.Claims, error) { return auth.Claims{UserID: "u1"}, nil }

func newMux(svc VideoService, maxBytes int64) *http.ServeMux {
	mux := http.NewServeMux()
	NewHandler(svc, maxBytes, "/api", slog.New(slog.NewTextHandler(io.Discard, nil))).Register(mux, httpx.RequireAuth(passAuth{}))
	return mux
}

func multipartBody(t *testing.T, files map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for name, content := range files {
		part, err := w.CreateFormFile("video", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte(content))
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

func TestUploadMultipleFilesReturns202(t *testing.T) {
	svc := &fakeService{}
	body, ct := multipartBody(t, map[string]string{"a.mp4": "aaa", "b.mov": "bbb"})
	req := httptest.NewRequest(http.MethodPost, "/videos", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	newMux(svc, 1<<20).ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body)
	}
	var resp struct{ Videos []videoResponse }
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	if len(resp.Videos) != 2 || len(svc.uploaded) != 2 {
		t.Fatalf("esperava 2 vídeos, veio %+v", resp)
	}
}

func TestUploadErrors(t *testing.T) {
	cases := []struct {
		name     string
		files    map[string]string
		maxBytes int64
		want     int
	}{
		{"formato inválido", map[string]string{"a.txt": "x"}, 1 << 20, http.StatusBadRequest},
		{"sem arquivos", map[string]string{}, 1 << 20, http.StatusBadRequest},
		{"muito grande", map[string]string{"a.mp4": strings.Repeat("x", 2048)}, 512, http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, ct := multipartBody(t, tc.files)
			req := httptest.NewRequest(http.MethodPost, "/videos", body)
			req.Header.Set("Content-Type", ct)
			req.Header.Set("Authorization", "Bearer x")
			rec := httptest.NewRecorder()
			newMux(&fakeService{}, tc.maxBytes).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, esperado %d (%s)", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

func TestRoutesRequireAuthentication(t *testing.T) {
	rec := httptest.NewRecorder()
	newMux(&fakeService{}, 1<<20).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/videos", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestListAndDownload(t *testing.T) {
	svc := &fakeService{videos: []domain.Video{
		{ID: "v1", OriginalFilename: "a.mp4", Status: domain.StatusDone, FrameCount: 3},
		{ID: "v2", OriginalFilename: "b.mp4", Status: domain.StatusProcessing},
	}}
	mux := newMux(svc, 1<<20)
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer x")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := get("/videos")
	var list struct{ Videos []videoResponse }
	_ = json.NewDecoder(rec.Body).Decode(&list)
	if len(list.Videos) != 2 || list.Videos[0].DownloadURL != "/api/videos/v1/download" || list.Videos[1].DownloadURL != "" {
		t.Fatalf("listagem inesperada: %+v", list)
	}

	if rec := get("/videos/v1/download"); rec.Code != http.StatusOK || rec.Body.String() != "ZIP" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "a_frames.zip") {
		t.Fatalf("download inesperado: %d %s", rec.Code, rec.Header())
	}
	if rec := get("/videos/v2/download"); rec.Code != http.StatusConflict {
		t.Fatalf("vídeo em processamento: status = %d", rec.Code)
	}
	if rec := get("/videos/nao-existe"); rec.Code != http.StatusNotFound {
		t.Fatalf("inexistente: status = %d", rec.Code)
	}
}
