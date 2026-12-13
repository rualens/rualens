package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/rualens/rualens/core/internal/config"
)

// sendTimeout bounds a whole SMTP session.
const sendTimeout = time.Minute

// Mailer sends email through the SMTP server its source gives at each
// send, so a change to the settings applies without a restart.
type Mailer struct {
	source func(context.Context) (config.SMTPConfig, error)
	// tlsConfig overrides the TLS settings (tests).
	tlsConfig *tls.Config
}

// ErrDisabled is returned when no SMTP server is configured.
var ErrDisabled = errors.New("notify: email is not configured")

// NewMailer returns a mailer that always uses cfg.
func NewMailer(cfg config.SMTPConfig) *Mailer {
	return NewMailerFrom(func(context.Context) (config.SMTPConfig, error) { return cfg, nil })
}

// NewMailerFrom returns a mailer that asks source for the SMTP settings at
// each send.
func NewMailerFrom(source func(context.Context) (config.SMTPConfig, error)) *Mailer {
	return &Mailer{source: source}
}

// Enabled reports whether an SMTP server is configured.
func (m *Mailer) Enabled(ctx context.Context) (bool, error) {
	cfg, err := m.source(ctx)
	return cfg.Enabled(), err
}

// Send delivers msg in a single SMTP session. It returns ErrDisabled when
// no SMTP server is configured.
func (m *Mailer) Send(ctx context.Context, msg Message) error {
	cfg, err := m.source(ctx)
	if err != nil {
		return err
	}
	if !cfg.Enabled() {
		return ErrDisabled
	}
	if len(msg.To) == 0 {
		return errors.New("notify: no recipients")
	}
	to := make([]*mail.Address, len(msg.To))
	for i, s := range msg.To {
		a, err := mail.ParseAddress(s)
		if err != nil {
			return fmt.Errorf("notify: invalid recipient %q: %w", s, err)
		}
		to[i] = a
	}
	body, err := build(cfg, msg, to, time.Now())
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	c, err := m.dial(ctx, cfg)
	if err != nil {
		return err
	}
	defer c.Close()

	if cfg.TLS == config.SMTPStartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("notify: smtp server does not support STARTTLS (set RUALENS_SMTP_TLS)")
		}
		if err := c.StartTLS(m.tls(cfg)); err != nil {
			return fmt.Errorf("notify: starttls: %w", err)
		}
	}
	if cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)); err != nil {
			return fmt.Errorf("notify: smtp auth: %w", err)
		}
	}
	if err := c.Mail(cfg.From.Address); err != nil {
		return fmt.Errorf("notify: smtp MAIL FROM: %w", err)
	}
	for _, a := range to {
		if err := c.Rcpt(a.Address); err != nil {
			return fmt.Errorf("notify: smtp RCPT TO %s: %w", a.Address, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("notify: smtp DATA: %w", err)
	}
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("notify: smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("notify: smtp DATA: %w", err)
	}
	return c.Quit()
}

// dial connects to the SMTP server of the instance settings. Unlike the
// addresses organizations configure (webhooks, IMAP sources), private
// addresses are allowed: only instance administrators set the server, and it
// is often a relay on the same network.
func (m *Mailer) dial(ctx context.Context, cfg config.SMTPConfig) (*smtp.Client, error) {
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	var conn net.Conn
	var err error
	if cfg.TLS == config.SMTPTLS {
		conn, err = (&tls.Dialer{Config: m.tls(cfg)}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("notify: connect to smtp server: %w", err)
	}
	// net/smtp has no context support: bound the session with a deadline and
	// abort it on cancellation.
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		stop()
		conn.Close()
		return nil, fmt.Errorf("notify: smtp greeting: %w", err)
	}
	return c, nil
}

func (m *Mailer) tls(cfg config.SMTPConfig) *tls.Config {
	if m.tlsConfig != nil {
		return m.tlsConfig
	}
	return &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
}

// build renders msg as a MIME message with CRLF line endings.
func build(cfg config.SMTPConfig, msg Message, to []*mail.Address, now time.Time) ([]byte, error) {
	var buf bytes.Buffer
	header := func(k, v string) { fmt.Fprintf(&buf, "%s: %s\r\n", k, v) }

	recipients := make([]string, len(to))
	for i, a := range to {
		recipients[i] = a.String()
	}
	header("From", cfg.From.String())
	header("To", strings.Join(recipients, ", "))
	header("Subject", mime.QEncoding.Encode("utf-8", msg.Subject))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", messageID(cfg.From.Address))
	header("MIME-Version", "1.0")

	if msg.HTML == "" {
		header("Content-Type", "text/plain; charset=utf-8")
		header("Content-Transfer-Encoding", "quoted-printable")
		buf.WriteString("\r\n")
		if err := writeQP(&buf, msg.Text); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}

	var parts bytes.Buffer
	mw := multipart.NewWriter(&parts)
	header("Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": mw.Boundary()}))
	buf.WriteString("\r\n")
	for _, p := range []struct{ contentType, body string }{
		{"text/plain; charset=utf-8", msg.Text},
		{"text/html; charset=utf-8", msg.HTML},
	} {
		w, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.contentType},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		if err := writeQP(w, p.body); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	buf.Write(parts.Bytes())
	return buf.Bytes(), nil
}

// writeQP writes s quoted-printable encoded; line breaks become CRLF.
func writeQP(w io.Writer, s string) error {
	qp := quotedprintable.NewWriter(w)
	if _, err := qp.Write([]byte(s)); err != nil {
		return err
	}
	return qp.Close()
}

func messageID(from string) string {
	domain := "localhost"
	if i := strings.LastIndexByte(from, '@'); i >= 0 {
		domain = from[i+1:]
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "<" + hex.EncodeToString(b) + "@" + domain + ">"
}

// IsPermanent reports whether err is a permanent SMTP failure (5xx reply), so
// retrying the same message is pointless.
func IsPermanent(err error) bool {
	var te *textproto.Error
	return errors.As(err, &te) && te.Code >= 500
}
