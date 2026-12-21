package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

type fakeStorage struct {
	downloaded []string
	uploaded   map[string]string
	failUpload bool
}

func (s *fakeStorage) Download(_ context.Context, key, dest string) error {
	s.downloaded = append(s.downloaded, key)
	return os.WriteFile(dest, []byte("video"), 0o644)
}

func (s *fakeStorage) Upload(_ context.Context, key, src, _ string) error {
	if s.failUpload {
		return errors.New("storage fora")
	}
	if _, err := os.Stat(src); err != nil {
		return err
	}
	s.uploaded[key] = src
	return nil
}

type fakeExtractor struct {
	frames int
	err    error
}

func (e fakeExtractor) Extract(_ context.Context, _, outDir string) ([]string, error) {
	if e.err != nil {
		return nil, e.err
	}
	var out []string
	for i := range e.frames {
		p := filepath.Join(outDir, fmt.Sprintf("frame_%05d.png", i+1))
		if err := os.WriteFile(p, []byte("png"), 0o644); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

type fakeArchiver struct{ files []string }

func (a *fakeArchiver) Archive(files []string, dest string) error {
	a.files = files
	return os.WriteFile(dest, []byte("zip"), 0o644)
}

type recordingPublisher struct {
	events []messaging.VideoStatusChanged
}

func (p *recordingPublisher) PublishStatus(_ context.Context, e messaging.VideoStatusChanged) error {
	p.events = append(p.events, e)
	return nil
}

var job = messaging.VideoUploaded{
	VideoID: "v1", UserID: "u1", UserEmail: "a@b.com", UserName: "Ana",
	OriginalFilename: "aula.mp4", StorageKey: "videos/u1/v1.mp4",
}

func newProcessor(t *testing.T, ext FrameExtractor, st *fakeStorage) (*Processor, *recordingPublisher, string) {
	t.Helper()
	work := t.TempDir()
	pub := &recordingPublisher{}
	p := NewProcessor(st, ext, &fakeArchiver{}, pub, work, func() time.Time { return time.Unix(0, 0) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	return p, pub, work
}

func TestProcessSuccess(t *testing.T) {
	st := &fakeStorage{uploaded: map[string]string{}}
	p, pub, work := newProcessor(t, fakeExtractor{frames: 3}, st)

	res, err := p.Process(context.Background(), job, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.FrameCount != 3 || res.ZipKey != "zips/u1/v1.zip" {
		t.Fatalf("resultado inesperado: %+v", res)
	}
	if _, ok := st.uploaded["zips/u1/v1.zip"]; !ok {
		t.Fatal("zip não enviado ao storage")
	}
	if len(pub.events) != 2 || pub.events[0].Status != messaging.StatusProcessing || pub.events[1].Status != messaging.StatusDone {
		t.Fatalf("eventos inesperados: %+v", pub.events)
	}
	if pub.events[1].FrameCount != 3 || pub.events[1].UserEmail != "a@b.com" {
		t.Fatalf("evento DONE incompleto: %+v", pub.events[1])
	}
	entries, _ := os.ReadDir(work)
	if len(entries) != 0 {
		t.Fatalf("diretório de trabalho deveria ser limpo, restou %d itens", len(entries))
	}
}

func TestProcessWithoutFramesIsPermanentFailure(t *testing.T) {
	p, _, _ := newProcessor(t, fakeExtractor{frames: 0}, &fakeStorage{uploaded: map[string]string{}})
	_, err := p.Process(context.Background(), job, 1)
	if !errors.Is(err, ErrInvalidVideo) || !IsPermanent(err) {
		t.Fatalf("esperava erro permanente, veio %v", err)
	}
}

func TestProcessStorageErrorIsTransient(t *testing.T) {
	p, _, _ := newProcessor(t, fakeExtractor{frames: 1}, &fakeStorage{uploaded: map[string]string{}, failUpload: true})
	_, err := p.Process(context.Background(), job, 1)
	if err == nil || IsPermanent(err) {
		t.Fatalf("esperava erro transitório, veio %v", err)
	}
}

func TestFailPublishesFriendlyMessage(t *testing.T) {
	p, pub, _ := newProcessor(t, fakeExtractor{}, &fakeStorage{})
	cause := fmt.Errorf("%w: ffmpeg: exit status 1: moov atom not found", ErrInvalidVideo)
	if err := p.Fail(context.Background(), job, 3, cause); err != nil {
		t.Fatal(err)
	}
	evt := pub.events[0]
	if evt.Status != messaging.StatusFailed || evt.Attempt != 3 || evt.Error != UserMessage(cause) {
		t.Fatalf("evento FAILED inesperado: %+v", evt)
	}
	if UserMessage(errors.New("timeout")) == UserMessage(cause) {
		t.Fatal("erros internos e vídeo inválido deveriam ter mensagens diferentes")
	}
}
