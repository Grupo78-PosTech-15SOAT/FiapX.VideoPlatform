package httpx

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestChainAppliesMiddlewaresInOrder(t *testing.T) {
	var order []string
	mw := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	h := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { order = append(order, "handler") }), mw("a"), mw("b"))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Join(order, ",") != "a,b,handler" {
		t.Fatalf("ordem inesperada: %v", order)
	}
}

func TestLoggingAndMetricsRecordStatus(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, _ *http.Request) { Error(w, http.StatusTeapot, "x") })
	h := Chain(mux, Logging(log), Metrics())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/42", nil))
	if rec.Code != http.StatusTeapot || !strings.Contains(buf.String(), "status=418") {
		t.Fatalf("log/status inesperado: %d %s", rec.Code, buf.String())
	}

	buf.Reset()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health", nil))
	if buf.Len() != 0 {
		t.Fatal("health check não deveria ser logado")
	}
}

func TestDecodeJSONLimitsBody(t *testing.T) {
	var v map[string]string
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"a":"b"}`))
	if err := DecodeJSON(httptest.NewRecorder(), req, &v); err != nil || v["a"] != "b" {
		t.Fatalf("decode falhou: %v %v", err, v)
	}
	big := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"a":"`+strings.Repeat("x", 2<<20)+`"}`))
	if err := DecodeJSON(httptest.NewRecorder(), big, &v); err == nil {
		t.Fatal("corpo acima de 1 MiB deveria ser rejeitado")
	}
}

func TestHealth(t *testing.T) {
	rec := httptest.NewRecorder()
	Health(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("health inesperado: %d %s", rec.Code, rec.Body)
	}
}

func TestServeShutsDownGracefully(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	srv := &http.Server{Addr: addr, Handler: http.HandlerFunc(Health), ReadHeaderTimeout: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, srv, slog.New(slog.NewTextHandler(io.Discard, nil))) }()

	var resp *http.Response
	for range 50 {
		if resp, err = http.Get("http://" + addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("servidor não respondeu: %v", err)
	}
	resp.Body.Close()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("shutdown deveria retornar nil, veio %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("servidor não encerrou")
	}
}

func TestServeReturnsListenError(t *testing.T) {
	srv := &http.Server{Addr: "endereco-invalido:-1", ReadHeaderTimeout: time.Second}
	if err := Serve(context.Background(), srv, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil {
		t.Fatal("esperava erro ao escutar em endereço inválido")
	}
}
