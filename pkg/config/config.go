// Package config lê configurações de variáveis de ambiente com valores padrão.
package config

import (
	"os"
	"strconv"
	"time"
)

// String devolve a variável de ambiente key ou def quando ausente/vazia.
func String(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

// Int devolve a variável de ambiente key como inteiro ou def quando ausente/inválida.
func Int(key string, def int) int {
	n, err := strconv.Atoi(os.Getenv(key))
	if err != nil {
		return def
	}
	return n
}

// Duration devolve a variável de ambiente key como time.Duration (ex.: "30s") ou def.
func Duration(key string, def time.Duration) time.Duration {
	d, err := time.ParseDuration(os.Getenv(key))
	if err != nil {
		return def
	}
	return d
}

// Bool devolve a variável de ambiente key como booleano ou def.
func Bool(key string, def bool) bool {
	b, err := strconv.ParseBool(os.Getenv(key))
	if err != nil {
		return def
	}
	return b
}
