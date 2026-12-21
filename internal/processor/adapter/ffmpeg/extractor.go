// Package ffmpeg extrai frames de vídeos usando o binário ffmpeg.
package ffmpeg

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/processor/usecase"
)

// Extractor executa o ffmpeg extraindo FPS frames por segundo em PNG.
type Extractor struct {
	Binary string
	FPS    string
}

// Extract extrai os frames e devolve os caminhos ordenados.
func (e Extractor) Extract(ctx context.Context, videoPath, outDir string) ([]string, error) {
	cmd := exec.CommandContext(ctx, e.Binary,
		"-hide_banner", "-loglevel", "error",
		"-i", videoPath,
		"-vf", "fps="+e.FPS,
		"-y", filepath.Join(outDir, "frame_%05d.png"),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("ffmpeg cancelado: %w", ctx.Err())
		}
		return nil, fmt.Errorf("%w: ffmpeg: %v: %s", usecase.ErrInvalidVideo, err, truncate(string(out), 500))
	}
	frames, err := filepath.Glob(filepath.Join(outDir, "*.png"))
	if err != nil {
		return nil, err
	}
	sort.Strings(frames)
	return frames, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
