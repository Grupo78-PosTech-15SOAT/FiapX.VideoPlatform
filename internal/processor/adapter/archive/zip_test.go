package archive

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveCreatesZipWithBaseNames(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, name := range []string{"frame_00001.png", "frame_00002.png"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("conteudo-"+name), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	dest := filepath.Join(dir, "out.zip")
	if err := (Zip{}).Archive(files, dest); err != nil {
		t.Fatal(err)
	}

	r, err := zip.OpenReader(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.File) != 2 {
		t.Fatalf("esperava 2 arquivos, veio %d", len(r.File))
	}
	for _, f := range r.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if string(b) != "conteudo-"+f.Name {
			t.Fatalf("conteúdo incorreto em %s: %q", f.Name, b)
		}
	}
}

func TestArchiveFailsForMissingFile(t *testing.T) {
	dir := t.TempDir()
	if err := (Zip{}).Archive([]string{filepath.Join(dir, "nao-existe.png")}, filepath.Join(dir, "out.zip")); err == nil {
		t.Fatal("esperava erro")
	}
}
