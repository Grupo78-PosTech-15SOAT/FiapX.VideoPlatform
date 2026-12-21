package ffmpeg

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/processor/usecase"
)

func requireFFmpeg(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg não instalado; teste de integração ignorado")
	}
	return bin
}

// Gera um vídeo sintético de 3s e confirma a extração de 1 frame por segundo.
func TestExtractFramesFromRealVideo(t *testing.T) {
	bin := requireFFmpeg(t)
	dir := t.TempDir()
	video := filepath.Join(dir, "in.mp4")
	gen := exec.Command(bin, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=duration=3:size=160x120:rate=10", "-pix_fmt", "yuv420p", video)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("gerar vídeo: %v %s", err, out)
	}
	frames, err := Extractor{Binary: bin, FPS: "1"}.Extract(context.Background(), video, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) < 3 {
		t.Fatalf("esperava ao menos 3 frames, veio %d", len(frames))
	}
}

func TestExtractInvalidVideoIsPermanentError(t *testing.T) {
	bin := requireFFmpeg(t)
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.mp4")
	_ = os.WriteFile(bad, []byte("isto não é um vídeo"), 0o644)
	_, err := Extractor{Binary: bin, FPS: "1"}.Extract(context.Background(), bad, dir)
	if !errors.Is(err, usecase.ErrInvalidVideo) {
		t.Fatalf("esperava ErrInvalidVideo, veio %v", err)
	}
}
