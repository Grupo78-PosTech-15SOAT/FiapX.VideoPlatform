// Package usecase monta e envia as notificações de conclusão/erro de processamento.
package usecase

import (
	"context"
	"fmt"
	"html"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

// Message é um e-mail a ser enviado.
type Message struct {
	To      string
	Subject string
	HTML    string
}

// Mailer envia e-mails.
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// Notifier decide se e como notificar o usuário a partir de um evento de status.
type Notifier struct {
	mailer        Mailer
	appURL        string
	notifySuccess bool
}

// NewNotifier cria o notificador. notifySuccess controla o e-mail de sucesso (erros são sempre notificados).
func NewNotifier(mailer Mailer, appURL string, notifySuccess bool) *Notifier {
	return &Notifier{mailer: mailer, appURL: appURL, notifySuccess: notifySuccess}
}

// Handle envia o e-mail correspondente ao evento, quando aplicável. Retorna se algo foi enviado.
func (n *Notifier) Handle(ctx context.Context, evt messaging.VideoStatusChanged) (bool, error) {
	msg, ok := BuildMessage(evt, n.appURL, n.notifySuccess)
	if !ok {
		return false, nil
	}
	if err := n.mailer.Send(ctx, msg); err != nil {
		return false, err
	}
	return true, nil
}

// BuildMessage monta o e-mail do evento. Retorna false quando não há o que notificar.
func BuildMessage(evt messaging.VideoStatusChanged, appURL string, notifySuccess bool) (Message, bool) {
	if evt.UserEmail == "" {
		return Message{}, false
	}
	name := html.EscapeString(evt.UserName)
	file := html.EscapeString(evt.OriginalFilename)
	link := html.EscapeString(appURL)

	switch evt.Status {
	case messaging.StatusFailed:
		return Message{
			To:      evt.UserEmail,
			Subject: fmt.Sprintf("FIAP X: falha ao processar %s", evt.OriginalFilename),
			HTML: fmt.Sprintf(`<p>Olá, %s.</p>
<p>Não conseguimos processar o vídeo <strong>%s</strong>.</p>
<p>Motivo: %s</p>
<p>Você pode acompanhar seus vídeos em <a href="%s">%s</a>.</p>`,
				name, file, html.EscapeString(evt.Error), link, link),
		}, true
	case messaging.StatusDone:
		if !notifySuccess {
			return Message{}, false
		}
		return Message{
			To:      evt.UserEmail,
			Subject: fmt.Sprintf("FIAP X: %s está pronto", evt.OriginalFilename),
			HTML: fmt.Sprintf(`<p>Olá, %s.</p>
<p>O vídeo <strong>%s</strong> foi processado: %d frames extraídos.</p>
<p>Faça o download do zip em <a href="%s">%s</a>.</p>`,
				name, file, evt.FrameCount, link, link),
		}, true
	default:
		return Message{}, false
	}
}
