// Package domain contém a entidade Video, seus status e regras de validação.
package domain

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

// Status representa a etapa de processamento do vídeo.
type Status string

// Status possíveis (máquina de estados: PENDING -> PROCESSING -> DONE | FAILED).
const (
	StatusPending    Status = messaging.StatusPending
	StatusProcessing Status = messaging.StatusProcessing
	StatusDone       Status = messaging.StatusDone
	StatusFailed     Status = messaging.StatusFailed
)

// IsFinal indica se o status não pode mais mudar.
func (s Status) IsFinal() bool { return s == StatusDone || s == StatusFailed }

// Valid indica se o status é conhecido.
func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusProcessing, StatusDone, StatusFailed:
		return true
	}
	return false
}

// Video é um vídeo enviado por um usuário e o resultado do seu processamento.
type Video struct {
	ID               string
	UserID           string
	OriginalFilename string
	StorageKey       string
	SizeBytes        int64
	Status           Status
	FrameCount       int
	ZipKey           string
	ErrorMessage     string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Erros de negócio do contexto de vídeos.
var (
	ErrNotFound          = errors.New("vídeo não encontrado")
	ErrNotReady          = errors.New("o vídeo ainda não terminou de ser processado")
	ErrProcessingFailed  = errors.New("o processamento do vídeo falhou; não há arquivo para baixar")
	ErrUnsupportedFormat = errors.New("formato não suportado; use mp4, avi, mov, mkv, wmv, flv ou webm")
	ErrEmptyFile         = errors.New("arquivo vazio")
	ErrFileTooLarge      = errors.New("arquivo excede o tamanho máximo permitido")
	// ErrInvalidStatusEvent indica um evento de status que nunca poderá ser aplicado (mensagem venenosa).
	ErrInvalidStatusEvent = errors.New("evento de status inválido")
)

var contentTypes = map[string]string{
	".mp4":  "video/mp4",
	".avi":  "video/x-msvideo",
	".mov":  "video/quicktime",
	".mkv":  "video/x-matroska",
	".wmv":  "video/x-ms-wmv",
	".flv":  "video/x-flv",
	".webm": "video/webm",
}

// ValidateFilename valida a extensão e devolve a extensão normalizada e o content-type.
func ValidateFilename(name string) (ext, contentType string, err error) {
	ext = strings.ToLower(filepath.Ext(name))
	ct, ok := contentTypes[ext]
	if !ok {
		return "", "", ErrUnsupportedFormat
	}
	return ext, ct, nil
}

// ZipFilename é o nome sugerido para download do zip de frames.
func (v Video) ZipFilename() string {
	base := strings.TrimSuffix(v.OriginalFilename, filepath.Ext(v.OriginalFilename))
	return base + "_frames.zip"
}
