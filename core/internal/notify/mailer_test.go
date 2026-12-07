package notify

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/notify/notifytest"
)

func testMailer(port int) *Mailer {
	return NewMailer(config.SMTPConfig{
		Host: "127.0.0.1",
		Port: port,
		From: &mail.Address{Name: "RuaLens", Address: "dmarc@example.com"},
		TLS:  config.SMTPNoTLS,
	})
}

func TestSend(t *testing.T) {
	port, data := notifytest.SMTP(t, "")
	err := testMailer(port).Send(context.Background(), Message{
		To:      []string{"Ana <ana@example.com>"},
		Subject: "Report für example.com",
		Text:    "Hello\nworld",
		HTML:    "<p>Hello</p>",
	})
	if err != nil {
		t.Fatal(err)
	}

	m, err := mail.ReadMessage(strings.NewReader(<-data))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Header.Get("From"); got != `"RuaLens" <dmarc@example.com>` {
		t.Errorf("From = %q", got)
	}
	if got := m.Header.Get("To"); got != `"Ana" <ana@example.com>` {
		t.Errorf("To = %q", got)
	}
	if got, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); got != "Report für example.com" {
		t.Errorf("Subject = %q", got)
	}
	if !strings.HasSuffix(m.Header.Get("Message-ID"), "@example.com>") {
		t.Errorf("Message-ID = %q", m.Header.Get("Message-ID"))
	}
	mediaType, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("Content-Type = %q, %v", m.Header.Get("Content-Type"), err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	var bodies []string
	for {
		p, err := mr.NextPart() // decodes quoted-printable
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		bodies = append(bodies, string(b))
	}
	if len(bodies) != 2 || bodies[0] != "Hello\r\nworld" || bodies[1] != "<p>Hello</p>" {
		t.Errorf("parts = %q", bodies)
	}
}

func TestSendPermanentFailure(t *testing.T) {
	port, _ := notifytest.SMTP(t, "gone@example.com")
	err := testMailer(port).Send(context.Background(), Message{To: []string{"gone@example.com"}, Subject: "x", Text: "x"})
	if err == nil || !IsPermanent(err) {
		t.Fatalf("err = %v, want permanent failure", err)
	}
}

func TestSendInvalidRecipient(t *testing.T) {
	m := testMailer(1)
	if err := m.Send(context.Background(), Message{To: []string{"not an address"}}); err == nil {
		t.Fatal("Send with invalid recipient succeeded")
	}
	if err := m.Send(context.Background(), Message{}); err == nil {
		t.Fatal("Send without recipients succeeded")
	}
}

func TestMailerDisabled(t *testing.T) {
	m := NewMailer(config.SMTPConfig{})
	if ok, err := m.Enabled(context.Background()); ok || err != nil {
		t.Errorf("Enabled = %v, %v without an SMTP host", ok, err)
	}
	if err := m.Send(context.Background(), Message{To: []string{"ana@example.com"}}); !errors.Is(err, ErrDisabled) {
		t.Errorf("Send = %v, want ErrDisabled", err)
	}
}
