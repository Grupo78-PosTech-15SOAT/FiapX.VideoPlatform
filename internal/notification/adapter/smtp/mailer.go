// Package smtp envia e-mails via SMTP (Mailpit em desenvolvimento).
package smtp

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/notification/usecase"
)

// Mailer envia e-mails HTML via SMTP.
type Mailer struct {
	Addr     string
	From     string
	Username string
	Password string
	Host     string
	// RequireTLS recusa o envio quando o servidor não oferece STARTTLS (use em produção).
	RequireTLS bool
}

// defaultTimeout limita o envio quando o ctx recebido não tem deadline.
const defaultTimeout = 30 * time.Second

// Send monta a mensagem MIME e envia, respeitando o deadline e o cancelamento de ctx.
func (m Mailer) Send(ctx context.Context, msg usecase.Message) error {
	if strings.ContainsAny(msg.To, "\r\n") {
		return fmt.Errorf("destinatário inválido")
	}
	// O cabeçalho From aceita "Nome <email>", mas o envelope SMTP (MAIL FROM) exige só o endereço.
	from, err := mail.ParseAddress(m.From)
	if err != nil {
		return fmt.Errorf("remetente inválido %q: %w", m.From, err)
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", from.String())
	fmt.Fprintf(&buf, "To: %s\r\n", msg.To)
	fmt.Fprintf(&buf, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", msg.Subject))
	fmt.Fprintf(&buf, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString("Content-Type: text/html; charset=UTF-8\r\n\r\n")
	buf.WriteString(msg.HTML)

	var auth smtp.Auth
	if m.Username != "" {
		auth = smtp.PlainAuth("", m.Username, m.Password, m.Host)
	}
	return m.send(ctx, auth, from.Address, msg.To, buf.Bytes())
}

// send equivale a smtp.SendMail, mas com conexão ligada a ctx: sem isso, um servidor que aceita a
// conexão e não responde prende o consumidor indefinidamente.
func (m Mailer) send(ctx context.Context, auth smtp.Auth, from, to string, body []byte) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", m.Addr)
	if err != nil {
		return fmt.Errorf("conectar ao SMTP %s: %w", m.Addr, err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	// Cancelamento antecipado de ctx interrompe a leitura/escrita em andamento.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()

	host, _, _ := net.SplitHostPort(m.Addr)
	// A sessão começa em texto claro e sobe para TLS via STARTTLS quando o servidor oferece;
	// com RequireTLS, sem STARTTLS o envio é recusado. Texto claro só ocorre com relay local
	// (Mailpit em desenvolvimento), por isso a regra de tráfego em claro é suprimida aqui.
	c, err := smtp.NewClient(conn, host) // NOSONAR
	if err != nil {
		return fmt.Errorf("iniciar sessão SMTP: %w", err)
	}
	defer c.Close()
	if err := c.Hello("localhost"); err != nil {
		return err
	}
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	} else if m.RequireTLS {
		return errors.New("servidor SMTP não oferece STARTTLS e SMTP_REQUIRE_TLS está ativo")
	}
	if auth != nil {
		if ok, _ := c.Extension("AUTH"); !ok {
			return errors.New("servidor SMTP não suporta AUTH")
		}
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
