package domain

import (
	"errors"
	"testing"
)

func TestValidateFilename(t *testing.T) {
	ok := []string{"a.mp4", "B.MOV", "c.mkv", "d.avi", "e.webm", "f.wmv", "g.flv"}
	for _, name := range ok {
		if _, _, err := ValidateFilename(name); err != nil {
			t.Errorf("%s deveria ser aceito: %v", name, err)
		}
	}
	for _, name := range []string{"a.pdf", "semextensao", "video.mp4.exe"} {
		if _, _, err := ValidateFilename(name); !errors.Is(err, ErrUnsupportedFormat) {
			t.Errorf("%s deveria ser rejeitado", name)
		}
	}
}

func TestStatus(t *testing.T) {
	if !StatusDone.IsFinal() || !StatusFailed.IsFinal() || StatusPending.IsFinal() || StatusProcessing.IsFinal() {
		t.Fatal("IsFinal incorreto")
	}
	if Status("OUTRO").Valid() {
		t.Fatal("status desconhecido não deveria ser válido")
	}
}

func TestZipFilename(t *testing.T) {
	if got := (Video{OriginalFilename: "minha aula.mp4"}).ZipFilename(); got != "minha aula_frames.zip" {
		t.Fatalf("ZipFilename = %s", got)
	}
}
