package notify

import (
	"bufio"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"testing"

	"github.com/rualens/rualens/core/internal/config"
)

// fakeSMTP accepts a single session and returns the DATA it received.
func fakeSMTP(t *testing.T, rejectRcpt string) (port int, data <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	ch := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		reply := func(s string) { io.WriteString(conn, s+"\r\n") }
		reply("220 fake ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"):
				reply("250-fake")
				reply("250 8BITMIME")
			case strings.HasPrefix(cmd, "RCPT") && rejectRcpt != "" && strings.Contains(cmd, strings.ToUpper(rejectRcpt)):
				reply("550 no such user")
			case strings.HasPrefix(cmd, "DATA"):
				reply("354 go ahead")
				var b strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					b.WriteString(l)
				}
				ch <- b.String()
				reply("250 queued")
			case strings.HasPrefix(cmd, "QUIT"):
				reply("221 bye")
				return
			default:
				reply("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, ch
}

func testMailer(port int) *Mailer {
	return NewMailer(config.SMTPConfig{
		Host: "127.0.0.1",
		Port: port,
		From: &mail.Address{Name: "RuaLens", Address: "dmarc@example.com"},
		TLS:  config.SMTPNoTLS,
	})
}

func TestSend(t *testing.T) {
	port, data := fakeSMTP(t, "")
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
	port, _ := fakeSMTP(t, "gone@example.com")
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

func TestNewMailerDisabled(t *testing.T) {
	if NewMailer(config.SMTPConfig{}) != nil {
		t.Fatal("NewMailer returned a mailer without SMTP host")
	}
}
