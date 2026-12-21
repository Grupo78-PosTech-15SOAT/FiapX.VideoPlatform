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
	maxFile  int64 // limite por arquivo (0 = sem limite), como o do Service
}

func (f *fakeService) Upload(_ context.Context, _ auth.Claims, filename string, content io.Reader) (domain.Video, error) {
	if _, _, err := domain.ValidateFilename(filename); err != nil {
		return domain.Video{}, err
	}
	n, err := io.Copy(io.Discard, content)
	if err != nil {
		return domain.Video{}, err
	}
	if f.maxFile > 0 && n > f.maxFile {
		return domain.Video{}, domain.ErrFileTooLarge
	}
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
	if v.Status == domain.StatusFailed {
		return nil, v, domain.ErrProcessingFailed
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
	var ordered [][2]string
	for name, content := range files {
		ordered = append(ordered, [2]string{name, content})
	}
	return orderedMultipartBody(t, ordered...)
}

// orderedMultipartBody monta o corpo multipart preservando a ordem das partes.
func orderedMultipartBody(t *testing.T, files ...[2]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range files {
		part, err := w.CreateFormFile("video", f[0])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte(f[1]))
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

func postVideos(t *testing.T, mux *http.ServeMux, body io.Reader, ct string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/videos", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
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

func TestUploadMixedFilesReturns202WithRejected(t *testing.T) {
	svc := &fakeService{maxFile: 10}
	body, ct := orderedMultipartBody(t,
		[2]string{"a.mp4", "aaa"},
		[2]string{"b.txt", "bbb"},
		[2]string{"c.mov", strings.Repeat("x", 100)}, // excede o limite por arquivo: a parte precisa ser descartada
		[2]string{"d.mkv", "ddd"},
	)
	rec := postVideos(t, newMux(svc, 1<<20), body, ct)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body)
	}
	var resp struct {
		Videos   []videoResponse
		Rejected []rejectedResponse
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Videos) != 2 || resp.Videos[0].Filename != "a.mp4" || resp.Videos[1].Filename != "d.mkv" {
		t.Fatalf("aceitos inesperados: %+v", resp.Videos)
	}
	want := []rejectedResponse{
		{Filename: "b.txt", Error: domain.ErrUnsupportedFormat.Error()},
		{Filename: "c.mov", Error: domain.ErrFileTooLarge.Error()},
	}
	if len(resp.Rejected) != len(want) || resp.Rejected[0] != want[0] || resp.Rejected[1] != want[1] {
		t.Fatalf("recusados = %+v, esperado %+v", resp.Rejected, want)
	}
}

func TestUploadAllValidOmitsRejected(t *testing.T) {
	body, ct := multipartBody(t, map[string]string{"a.mp4": "aaa"})
	rec := postVideos(t, newMux(&fakeService{}, 1<<20), body, ct)
	if rec.Code != http.StatusAccepted || strings.Contains(rec.Body.String(), "rejected") {
		t.Fatalf("resposta inesperada: %d %s", rec.Code, rec.Body)
	}
}

func TestUploadAllInvalidKeepsErrorResponse(t *testing.T) {
	cases := []struct {
		name    string
		files   [][2]string
		want    int
		wantMsg string
	}{
		{"formatos inválidos", [][2]string{{"a.txt", "x"}, {"b.doc", "y"}}, http.StatusBadRequest, "a.txt: " + domain.ErrUnsupportedFormat.Error()},
		{"todos grandes demais", [][2]string{{"a.mp4", strings.Repeat("x", 100)}, {"b.txt", "y"}}, http.StatusRequestEntityTooLarge, domain.ErrFileTooLarge.Error()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{maxFile: 10}
			body, ct := orderedMultipartBody(t, tc.files...)
			rec := postVideos(t, newMux(svc, 1<<20), body, ct)
			var resp struct{ Error string }
			_ = json.NewDecoder(rec.Body).Decode(&resp)
			if rec.Code != tc.want || resp.Error != tc.wantMsg || len(svc.uploaded) != 0 {
				t.Fatalf("status = %d, erro = %q; esperado %d %q", rec.Code, resp.Error, tc.want, tc.wantMsg)
			}
		})
	}
}

func TestUploadStopsWhenRequestExceedsLimit(t *testing.T) {
	svc := &fakeService{}
	body, ct := orderedMultipartBody(t, [2]string{"a.mp4", "aaa"}, [2]string{"b.mp4", strings.Repeat("x", 4096)}, [2]string{"c.mp4", "ccc"})
	rec := postVideos(t, newMux(svc, 1024), body, ct)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body)
	}
	var resp struct {
		Videos   []videoResponse
		Rejected []rejectedResponse
	}
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	if len(resp.Videos) != 1 || len(svc.uploaded) != 1 || len(resp.Rejected) != 2 ||
		resp.Rejected[0].Filename != "b.mp4" || resp.Rejected[1].Filename != "" {
		t.Fatalf("resposta inesperada: %+v", resp)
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
		{ID: "v3", OriginalFilename: "c.mp4", Status: domain.StatusFailed, ErrorMessage: "ffmpeg falhou"},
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
	if len(list.Videos) != 3 || list.Videos[0].DownloadURL != "/api/videos/v1/download" || list.Videos[1].DownloadURL != "" {
		t.Fatalf("listagem inesperada: %+v", list)
	}

	if rec := get("/videos/v1/download"); rec.Code != http.StatusOK || rec.Body.String() != "ZIP" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "a_frames.zip") {
		t.Fatalf("download inesperado: %d %s", rec.Code, rec.Header())
	}
	if rec := get("/videos/v2/download"); rec.Code != http.StatusConflict {
		t.Fatalf("vídeo em processamento: status = %d", rec.Code)
	}
	if rec := get("/videos/v3/download"); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "processamento do vídeo falhou") {
		t.Fatalf("vídeo com falha: %d %s", rec.Code, rec.Body)
	}
	if rec := get("/videos/nao-existe"); rec.Code != http.StatusNotFound {
		t.Fatalf("inexistente: status = %d", rec.Code)
	}
}
