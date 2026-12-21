package usecase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/auth"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

// ---------- fakes

type fakeRepo struct {
	videos    map[string]domain.Video
	outbox    []OutboxEvent
	createErr error
	listCalls int
	updates   []StatusUpdate
}

func newFakeRepo() *fakeRepo { return &fakeRepo{videos: map[string]domain.Video{}} }

func (r *fakeRepo) CreateWithOutbox(_ context.Context, v domain.Video, evt OutboxEvent) error {
	if r.createErr != nil {
		return r.createErr
	}
	r.videos[v.ID] = v
	r.outbox = append(r.outbox, evt)
	return nil
}

func (r *fakeRepo) ListByUser(_ context.Context, userID string) ([]domain.Video, error) {
	r.listCalls++
	var out []domain.Video
	for _, v := range r.videos {
		if v.UserID == userID {
			out = append(out, v)
		}
	}
	return out, nil
}

func (r *fakeRepo) FindByID(_ context.Context, id string) (domain.Video, error) {
	v, ok := r.videos[id]
	if !ok {
		return domain.Video{}, domain.ErrNotFound
	}
	return v, nil
}

func (r *fakeRepo) ApplyStatus(_ context.Context, u StatusUpdate) (bool, error) {
	r.updates = append(r.updates, u)
	v, ok := r.videos[u.VideoID]
	if !ok || v.Status.IsFinal() {
		return false, nil
	}
	v.Status = u.Status
	r.videos[u.VideoID] = v
	return true, nil
}

type fakeStorage struct {
	objects map[string][]byte
	deleted []string
}

func newFakeStorage() *fakeStorage { return &fakeStorage{objects: map[string][]byte{}} }

func (s *fakeStorage) Put(_ context.Context, key string, r io.Reader, _ string) (int64, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return 0, err
	}
	s.objects[key] = b
	return int64(len(b)), nil
}

func (s *fakeStorage) Get(_ context.Context, key string) (io.ReadCloser, error) {
	b, ok := s.objects[key]
	if !ok {
		return nil, errors.New("não existe")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (s *fakeStorage) Delete(_ context.Context, key string) error {
	s.deleted = append(s.deleted, key)
	delete(s.objects, key)
	return nil
}

type fakeCache struct {
	lists       map[string][]domain.Video
	invalidated []string
}

func (c *fakeCache) GetList(_ context.Context, userID string) ([]domain.Video, bool) {
	v, ok := c.lists[userID]
	return v, ok
}
func (c *fakeCache) SetList(_ context.Context, userID string, v []domain.Video) { c.lists[userID] = v }
func (c *fakeCache) Invalidate(_ context.Context, userID string) {
	c.invalidated = append(c.invalidated, userID)
	delete(c.lists, userID)
}

type fixture struct {
	svc     *Service
	repo    *fakeRepo
	storage *fakeStorage
	cache   *fakeCache
}

func newFixture(maxBytes int64) fixture {
	f := fixture{repo: newFakeRepo(), storage: newFakeStorage(), cache: &fakeCache{lists: map[string][]domain.Video{}}}
	f.svc = NewService(Options{
		Repo: f.repo, Storage: f.storage, Cache: f.cache, MaxBytes: maxBytes,
		NewID: func() string { return "vid-1" },
		Now:   func() time.Time { return time.Unix(1000, 0).UTC() },
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return f
}

var user = auth.Claims{UserID: "user-1", Email: "ana@fiapx.com", Name: "Ana"}

// ---------- testes

func TestUploadStoresVideoAndOutboxEvent(t *testing.T) {
	f := newFixture(1024)
	v, err := f.svc.Upload(context.Background(), user, "Aula.MP4", strings.NewReader("conteudo"))
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != domain.StatusPending || v.SizeBytes != 8 || v.StorageKey != "videos/user-1/vid-1.mp4" {
		t.Fatalf("vídeo inesperado: %+v", v)
	}
	if string(f.storage.objects[v.StorageKey]) != "conteudo" {
		t.Fatal("conteúdo não gravado no storage")
	}
	if len(f.repo.outbox) != 1 || f.repo.outbox[0].RoutingKey != messaging.RKVideoUploaded {
		t.Fatalf("evento de outbox não gravado: %+v", f.repo.outbox)
	}
	var evt messaging.VideoUploaded
	if err := json.Unmarshal(f.repo.outbox[0].Payload, &evt); err != nil {
		t.Fatal(err)
	}
	if evt.VideoID != "vid-1" || evt.UserEmail != user.Email || evt.StorageKey != v.StorageKey {
		t.Fatalf("payload inesperado: %+v", evt)
	}
	if len(f.cache.invalidated) != 1 {
		t.Fatal("cache do usuário deveria ser invalidado")
	}
}

func TestUploadRejectsUnsupportedFormat(t *testing.T) {
	f := newFixture(1024)
	if _, err := f.svc.Upload(context.Background(), user, "doc.pdf", strings.NewReader("x")); !errors.Is(err, domain.ErrUnsupportedFormat) {
		t.Fatalf("esperava ErrUnsupportedFormat, veio %v", err)
	}
	if len(f.storage.objects) != 0 {
		t.Fatal("nada deveria ser gravado")
	}
}

func TestUploadRejectsEmptyFile(t *testing.T) {
	f := newFixture(1024)
	if _, err := f.svc.Upload(context.Background(), user, "a.mp4", strings.NewReader("")); !errors.Is(err, domain.ErrEmptyFile) {
		t.Fatalf("esperava ErrEmptyFile, veio %v", err)
	}
	if len(f.storage.deleted) != 1 {
		t.Fatal("objeto vazio deveria ser removido")
	}
}

func TestUploadRejectsFileTooLarge(t *testing.T) {
	f := newFixture(4)
	if _, err := f.svc.Upload(context.Background(), user, "a.mp4", strings.NewReader("12345")); !errors.Is(err, domain.ErrFileTooLarge) {
		t.Fatalf("esperava ErrFileTooLarge, veio %v", err)
	}
	if len(f.repo.videos) != 0 {
		t.Fatal("vídeo não deveria ser registrado")
	}
}

func TestUploadAcceptsFileAtExactLimit(t *testing.T) {
	f := newFixture(4)
	if _, err := f.svc.Upload(context.Background(), user, "a.mp4", strings.NewReader("1234")); err != nil {
		t.Fatalf("arquivo no limite deveria ser aceito: %v", err)
	}
}

func TestUploadCompensatesWhenRepositoryFails(t *testing.T) {
	f := newFixture(1024)
	f.repo.createErr = errors.New("db fora")
	if _, err := f.svc.Upload(context.Background(), user, "a.mp4", strings.NewReader("x")); err == nil {
		t.Fatal("esperava erro")
	}
	if len(f.storage.deleted) != 1 || len(f.storage.objects) != 0 {
		t.Fatal("objeto órfão deveria ser removido do storage")
	}
}

func TestListUsesCache(t *testing.T) {
	f := newFixture(1024)
	_, _ = f.svc.Upload(context.Background(), user, "a.mp4", strings.NewReader("x"))

	for range 3 {
		videos, err := f.svc.List(context.Background(), user.UserID)
		if err != nil || len(videos) != 1 {
			t.Fatalf("listagem inesperada: %v %v", videos, err)
		}
	}
	if f.repo.listCalls != 1 {
		t.Fatalf("repositório consultado %d vezes; esperado 1 (demais via cache)", f.repo.listCalls)
	}
}

func TestGetHidesVideosFromOtherUsers(t *testing.T) {
	f := newFixture(1024)
	_, _ = f.svc.Upload(context.Background(), user, "a.mp4", strings.NewReader("x"))
	if _, err := f.svc.Get(context.Background(), "intruso", "vid-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("esperava ErrNotFound, veio %v", err)
	}
}

func TestDownloadRequiresDoneStatus(t *testing.T) {
	f := newFixture(1024)
	_, _ = f.svc.Upload(context.Background(), user, "a.mp4", strings.NewReader("x"))
	if _, _, err := f.svc.Download(context.Background(), user.UserID, "vid-1"); !errors.Is(err, domain.ErrNotReady) {
		t.Fatalf("esperava ErrNotReady, veio %v", err)
	}

	v := f.repo.videos["vid-1"]
	v.Status, v.ZipKey = domain.StatusDone, "zips/user-1/vid-1.zip"
	f.repo.videos["vid-1"] = v
	f.storage.objects[v.ZipKey] = []byte("zip")

	rc, got, err := f.svc.Download(context.Background(), user.UserID, "vid-1")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	if string(b) != "zip" || got.ZipFilename() != "a_frames.zip" {
		t.Fatalf("download inesperado: %q %s", b, got.ZipFilename())
	}
}

func TestDownloadFailedVideoReturnsProcessingFailed(t *testing.T) {
	f := newFixture(1024)
	_, _ = f.svc.Upload(context.Background(), user, "a.mp4", strings.NewReader("x"))
	v := f.repo.videos["vid-1"]
	v.Status, v.ErrorMessage = domain.StatusFailed, "ffmpeg falhou"
	f.repo.videos["vid-1"] = v

	_, _, err := f.svc.Download(context.Background(), user.UserID, "vid-1")
	if !errors.Is(err, domain.ErrProcessingFailed) || errors.Is(err, domain.ErrNotReady) {
		t.Fatalf("esperava ErrProcessingFailed, veio %v", err)
	}
}

func TestApplyStatus(t *testing.T) {
	f := newFixture(1024)
	_, _ = f.svc.Upload(context.Background(), user, "a.mp4", strings.NewReader("x"))
	f.cache.invalidated = nil

	err := f.svc.ApplyStatus(context.Background(), messaging.VideoStatusChanged{
		VideoID: "vid-1", UserID: user.UserID, Status: messaging.StatusDone, FrameCount: 10, ZipKey: "z",
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.repo.videos["vid-1"].Status != domain.StatusDone || len(f.cache.invalidated) != 1 {
		t.Fatal("status deveria ser aplicado e cache invalidado")
	}

	// Evento atrasado não regride um status final nem invalida o cache.
	_ = f.svc.ApplyStatus(context.Background(), messaging.VideoStatusChanged{VideoID: "vid-1", UserID: user.UserID, Status: messaging.StatusProcessing})
	if f.repo.videos["vid-1"].Status != domain.StatusDone || len(f.cache.invalidated) != 1 {
		t.Fatal("evento fora de ordem não deveria alterar status final")
	}

	if err := f.svc.ApplyStatus(context.Background(), messaging.VideoStatusChanged{VideoID: "vid-1", Status: "XYZ"}); !errors.Is(err, domain.ErrInvalidStatusEvent) {
		t.Fatalf("status desconhecido deveria ser rejeitado com ErrInvalidStatusEvent: %v", err)
	}
}
