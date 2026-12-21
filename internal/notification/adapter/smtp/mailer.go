// Package smtp envia e-mails via SMTP (Mailpit em desenvolvimento).
package smtp

import (
	"bytes"
	"context"
	"fmt"
	"mime"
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
}

// Send monta a mensagem MIME e envia.
func (m Mailer) Send(_ context.Context, msg usecase.Message) error {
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
	return smtp.SendMail(m.Addr, auth, from.Address, []string{msg.To}, buf.Bytes())
}
