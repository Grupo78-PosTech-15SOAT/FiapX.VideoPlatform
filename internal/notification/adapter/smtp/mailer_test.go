package smtp

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/notification/usecase"
)

// fakeSMTP aceita uma conexão, registra os comandos recebidos e responde como um servidor SMTP mínimo.
func fakeSMTP(t *testing.T) (addr string, commands chan []string) {
	return fakeSMTPWith(t, nil)
}

// fakeSMTPWith permite sobrescrever a resposta a comandos pelo prefixo (ex.: "RCPT" → "550 ...").
func fakeSMTPWith(t *testing.T, replies map[string]string) (addr string, commands chan []string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	commands = make(chan []string, 1)
	go func() {
		defer ln.Close()
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		write := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		var got []string
		write("220 fake")
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				commands <- got
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				got = append(got, "DATA:"+line)
				if line == "." {
					inData = false
					write("250 ok")
				}
				continue
			}
			got = append(got, line)
			if reply, ok := replyFor(replies, line); ok {
				write(reply)
				continue
			}
			switch {
			case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
				write("250 fake")
			case strings.HasPrefix(line, "DATA"):
				inData = true
				write("354 go")
			case strings.HasPrefix(line, "QUIT"):
				write("221 bye")
				commands <- got
				return
			default:
				write("250 ok")
			}
		}
	}()
	return ln.Addr().String(), commands
}

func TestSendUsesBareAddressInEnvelope(t *testing.T) {
	addr, commands := fakeSMTP(t)
	m := Mailer{Addr: addr, From: "FIAP X <no-reply@fiapx.local>"}
	err := m.Send(context.Background(), usecase.Message{To: "ana@fiapx.com", Subject: "Olá ✓", HTML: "<p>oi</p>"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(<-commands, "\n")
	if !strings.Contains(got, "MAIL FROM:<no-reply@fiapx.local>") {
		t.Fatalf("envelope deveria conter apenas o endereço:\n%s", got)
	}
	if !strings.Contains(got, "RCPT TO:<ana@fiapx.com>") || !strings.Contains(got, "=?utf-8?q?") {
		t.Fatalf("destinatário ou assunto codificado ausente:\n%s", got)
	}
}

func TestSendRejectsHeaderInjection(t *testing.T) {
	m := Mailer{Addr: "127.0.0.1:1", From: "a@b.com"}
	if err := m.Send(context.Background(), usecase.Message{To: "a@b.com\r\nBcc: x@y.com"}); err == nil {
		t.Fatal("esperava erro para destinatário com quebra de linha")
	}
}

func TestSendTimesOutWhenServerNeverResponds(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		// Aceita a conexão e não envia nem o banner 220.
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		time.Sleep(5 * time.Second)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = Mailer{Addr: ln.Addr().String(), From: "a@b.com"}.Send(ctx, usecase.Message{To: "c@d.com"})
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("esperava erro de timeout, obtido %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("envio deveria respeitar o deadline do ctx; levou %s", elapsed)
	}
}

func replyFor(replies map[string]string, line string) (string, bool) {
	for prefix, reply := range replies {
		if strings.HasPrefix(line, prefix) {
			return reply, true
		}
	}
	return "", false
}

var msg = usecase.Message{To: "ana@fiapx.com", Subject: "s", HTML: "<p>oi</p>"}

func TestSendFailsWhenServerIsUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	if err := (Mailer{Addr: addr, From: "a@b.com"}).Send(context.Background(), msg); err == nil {
		t.Fatal("esperava erro ao conectar em porta fechada")
	}
}

func TestSendRejectsInvalidFrom(t *testing.T) {
	if err := (Mailer{Addr: "127.0.0.1:1", From: "não é e-mail"}).Send(context.Background(), msg); err == nil {
		t.Fatal("esperava erro para remetente inválido")
	}
}

func TestSendReturnsServerRejections(t *testing.T) {
	for _, cmd := range []string{"MAIL", "RCPT", "DATA"} {
		addr, _ := fakeSMTPWith(t, map[string]string{cmd: "550 recusado"})
		if err := (Mailer{Addr: addr, From: "a@b.com"}).Send(context.Background(), msg); err == nil {
			t.Fatalf("%s recusado deveria resultar em erro", cmd)
		}
	}
}

func TestSendRequiresTLSWhenConfigured(t *testing.T) {
	addr, _ := fakeSMTP(t)
	err := Mailer{Addr: addr, From: "a@b.com", RequireTLS: true}.Send(context.Background(), msg)
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("sem STARTTLS o envio deveria ser recusado, obtido %v", err)
	}
}

func TestSendFailsWhenAuthIsNotSupported(t *testing.T) {
	addr, _ := fakeSMTP(t)
	err := Mailer{Addr: addr, From: "a@b.com", Username: "u", Password: "p", Host: "127.0.0.1"}.Send(context.Background(), msg)
	if err == nil || !strings.Contains(err.Error(), "AUTH") {
		t.Fatalf("servidor sem AUTH deveria resultar em erro, obtido %v", err)
	}
}

func TestSendStopsWhenContextIsCanceled(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		time.Sleep(5 * time.Second)
	}()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	if err := (Mailer{Addr: ln.Addr().String(), From: "a@b.com"}).Send(ctx, msg); err == nil {
		t.Fatal("cancelar o ctx deveria interromper o envio")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("cancelamento deveria ser imediato; levou %s", elapsed)
	}
}
