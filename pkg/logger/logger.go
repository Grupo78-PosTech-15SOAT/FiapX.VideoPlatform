// Package logger configura logs estruturados em JSON (slog) para todos os serviços.
package logger

import (
	"log/slog"
	"os"
	"strings"
)

// New cria o logger padrão do serviço, já com o atributo "service".
func New(service string) *slog.Logger {
	level := slog.LevelInfo
	if strings.EqualFold(os.Getenv("LOG_LEVEL"), "debug") {
		level = slog.LevelDebug
	}
	l := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})).With("service", service)
	slog.SetDefault(l)
	return l
}
