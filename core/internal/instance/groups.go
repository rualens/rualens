package instance

import (
	"context"
	"net/mail"
	"strings"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/sources"
)

// Groups returns the groups of settings of the instance, in the order the
// app shows them.
func Groups() []Group { return []Group{SMTP, Google, Microsoft} }

// The names of the groups.
const (
	GroupSMTP      = "smtp"
	GroupGoogle    = "google"
	GroupMicrosoft = "microsoft"
)

// SMTP is the server RuaLens sends email through. Without a host, email is
// off.
var SMTP = Group{
	Name: GroupSMTP,
	Lock: "RUALENS_SMTP_HOST",
	Fields: []Field{
		{Name: "host", Env: "RUALENS_SMTP_HOST"},
		// 0 uses the usual port of the TLS mode.
		{Name: "port", Env: "RUALENS_SMTP_PORT", Kind: Int},
		{Name: "tls", Env: "RUALENS_SMTP_TLS", Default: config.SMTPStartTLS},
		{Name: "username", Env: "RUALENS_SMTP_USERNAME"},
		{Name: "password", Env: "RUALENS_SMTP_PASSWORD", Secret: true},
		{Name: "from", Env: "RUALENS_SMTP_FROM"},
	},
	Validate: func(v Values) error {
		_, err := smtpConfig(v)
		return err
	},
}

// SMTPConfig returns the SMTP settings in effect; without a host, email is
// off.
func (s *Store) SMTPConfig(ctx context.Context) (config.SMTPConfig, error) {
	st, err := s.Get(ctx, GroupSMTP)
	if err != nil {
		return config.SMTPConfig{}, err
	}
	return smtpConfig(st.Values)
}

func smtpConfig(v Values) (config.SMTPConfig, error) {
	c := config.SMTPConfig{
		Host:     strings.TrimSpace(v.String("host")),
		Username: v.String("username"),
		Password: v.String("password"),
		TLS:      strings.ToLower(v.String("tls")),
		Port:     v.Int("port"),
	}
	if c.Host == "" {
		return config.SMTPConfig{}, nil
	}
	defaultPort := 587
	switch c.TLS {
	case config.SMTPStartTLS:
	case config.SMTPTLS:
		defaultPort = 465
	case config.SMTPNoTLS:
		defaultPort = 25
	default:
		return config.SMTPConfig{}, Invalid("tls must be starttls, tls or none")
	}
	if c.Port == 0 {
		c.Port = defaultPort
	}
	if c.Port < 1 || c.Port > 65535 {
		return config.SMTPConfig{}, Invalid("port must be between 1 and 65535")
	}
	from, err := mail.ParseAddress(v.String("from"))
	if err != nil {
		return config.SMTPConfig{}, Invalid("from must be an email address, such as RuaLens <dmarc@example.com>")
	}
	c.From = from
	return c, nil
}

// Google is the OAuth client Gmail sources authorize with. Without one, the
// connector is hidden.
var Google = Group{
	Name: GroupGoogle,
	Lock: "RUALENS_GOOGLE_CLIENT_ID",
	Fields: []Field{
		{Name: "client_id", Env: "RUALENS_GOOGLE_CLIENT_ID"},
		{Name: "client_secret", Env: "RUALENS_GOOGLE_CLIENT_SECRET", Secret: true},
	},
	Validate: validateClient,
}

// Microsoft is the Entra ID app Microsoft 365 sources authorize with.
// Without one, the connector is hidden.
var Microsoft = Group{
	Name: GroupMicrosoft,
	Lock: "RUALENS_MICROSOFT_CLIENT_ID",
	Fields: []Field{
		{Name: "client_id", Env: "RUALENS_MICROSOFT_CLIENT_ID"},
		{Name: "client_secret", Env: "RUALENS_MICROSOFT_CLIENT_SECRET", Secret: true},
		// A tenant ID or domain, or common, organizations or consumers.
		{Name: "tenant", Env: "RUALENS_MICROSOFT_TENANT", Default: "common"},
	},
	Validate: func(v Values) error {
		if strings.TrimSpace(v.String("tenant")) == "" {
			return Invalid("tenant is required: a tenant ID or domain, or common, organizations or consumers")
		}
		return validateClient(v)
	},
}

func validateClient(v Values) error {
	if strings.TrimSpace(v.String("client_id")) != "" && v.String("client_secret") == "" {
		return Invalid("client_secret is required with client_id")
	}
	return nil
}

// OAuthOptions returns the OAuth clients of the mailbox connectors in effect,
// for sources.NewRegistryFrom.
func (s *Store) OAuthOptions(ctx context.Context) (sources.OAuthOptions, error) {
	var o sources.OAuthOptions
	g, err := s.Get(ctx, GroupGoogle)
	if err != nil {
		return o, err
	}
	m, err := s.Get(ctx, GroupMicrosoft)
	if err != nil {
		return o, err
	}
	o.Google = sources.OAuthClient{ClientID: strings.TrimSpace(g.Values.String("client_id")), ClientSecret: g.Values.String("client_secret")}
	o.Microsoft = sources.OAuthClient{ClientID: strings.TrimSpace(m.Values.String("client_id")), ClientSecret: m.Values.String("client_secret")}
	o.MicrosoftTenant = strings.TrimSpace(m.Values.String("tenant"))
	return o, nil
}
