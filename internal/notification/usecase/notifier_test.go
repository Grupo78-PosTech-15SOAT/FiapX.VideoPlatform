package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/pkg/messaging"
)

type fakeMailer struct {
	sent []Message
	err  error
}

func (m *fakeMailer) Send(_ context.Context, msg Message) error {
	if m.err != nil {
		return m.err
	}
	m.sent = append(m.sent, msg)
	return nil
}

func evt(status string) messaging.VideoStatusChanged {
	return messaging.VideoStatusChanged{
		VideoID: "v1", UserEmail: "ana@fiapx.com", UserName: "Ana", OriginalFilename: "aula.mp4",
		Status: status, FrameCount: 12, Error: "vídeo inválido",
	}
}

func TestFailureIsAlwaysNotified(t *testing.T) {
	m := &fakeMailer{}
	sent, err := NewNotifier(m, "http://app", false).Handle(context.Background(), evt(messaging.StatusFailed))
	if err != nil || !sent || len(m.sent) != 1 {
		t.Fatalf("esperava e-mail de falha: sent=%v err=%v", sent, err)
	}
	msg := m.sent[0]
	if msg.To != "ana@fiapx.com" || !strings.Contains(msg.Subject, "falha") || !strings.Contains(msg.HTML, "vídeo inválido") {
		t.Fatalf("mensagem inesperada: %+v", msg)
	}
}

func TestSuccessNotificationIsOptional(t *testing.T) {
	m := &fakeMailer{}
	if sent, _ := NewNotifier(m, "http://app", false).Handle(context.Background(), evt(messaging.StatusDone)); sent {
		t.Fatal("sucesso não deveria notificar quando desabilitado")
	}
	if sent, _ := NewNotifier(m, "http://app", true).Handle(context.Background(), evt(messaging.StatusDone)); !sent {
		t.Fatal("sucesso deveria notificar quando habilitado")
	}
	if !strings.Contains(m.sent[0].HTML, "12 frames") {
		t.Fatalf("e-mail de sucesso deveria informar os frames: %s", m.sent[0].HTML)
	}
}

func TestIgnoresIntermediateStatusAndMissingEmail(t *testing.T) {
	if _, ok := BuildMessage(evt(messaging.StatusProcessing), "", true); ok {
		t.Fatal("PROCESSING não deveria gerar e-mail")
	}
	e := evt(messaging.StatusFailed)
	e.UserEmail = ""
	if _, ok := BuildMessage(e, "", true); ok {
		t.Fatal("sem destinatário não há o que enviar")
	}
}

func TestHTMLIsEscaped(t *testing.T) {
	e := evt(messaging.StatusFailed)
	e.OriginalFilename = "<script>alert(1)</script>.mp4"
	msg, _ := BuildMessage(e, "http://app", true)
	if strings.Contains(msg.HTML, "<script>") {
		t.Fatal("nome do arquivo deveria ser escapado no HTML")
	}
}

func TestMailerErrorIsReturned(t *testing.T) {
	_, err := NewNotifier(&fakeMailer{err: errors.New("smtp fora")}, "", true).Handle(context.Background(), evt(messaging.StatusFailed))
	if err == nil {
		t.Fatal("erro do SMTP deveria ser propagado para nova tentativa")
	}
}
