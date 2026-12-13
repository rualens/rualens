package instance

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/locale"
	"github.com/rualens/rualens/core/internal/retention"
	"github.com/rualens/rualens/core/internal/sources"
)

// Groups returns the groups of settings of the instance, in the order the
// app shows them.
func Groups() []Group {
	return []Group{Organizations, Registration, Language, Retention, Uploads, SMTP, Google, Microsoft}
}

// The names of the groups.
const (
	GroupOrganizations = "organizations"
	GroupRegistration  = "registration"
	GroupLanguage      = "language"
	GroupRetention     = "retention"
	GroupUploads       = "uploads"
	GroupSMTP          = "smtp"
	GroupGoogle        = "google"
	GroupMicrosoft     = "microsoft"
)

// SMTP is the server RuaLens sends email through. Without a host, email is
// off.
var SMTP = Group{
	Name: GroupSMTP,
	Lock: []string{"RUALENS_SMTP_HOST"},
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
		return config.SMTPConfig{}, InvalidMsg("smtp_port_range", "port must be between 1 and 65535")
	}
	from, err := mail.ParseAddress(v.String("from"))
	if err != nil {
		return config.SMTPConfig{}, InvalidMsg("smtp_from_invalid", "from must be an email address, such as RuaLens <dmarc@example.com>")
	}
	c.From = from
	return c, nil
}

// Google is the OAuth client Gmail sources authorize with. Without one, the
// connector is hidden.
var Google = Group{
	Name: GroupGoogle,
	Lock: []string{"RUALENS_GOOGLE_CLIENT_ID"},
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
	Lock: []string{"RUALENS_MICROSOFT_CLIENT_ID"},
	Fields: []Field{
		{Name: "client_id", Env: "RUALENS_MICROSOFT_CLIENT_ID"},
		{Name: "client_secret", Env: "RUALENS_MICROSOFT_CLIENT_SECRET", Secret: true},
		// A tenant ID or domain, or common, organizations or consumers.
		{Name: "tenant", Env: "RUALENS_MICROSOFT_TENANT", Default: "common"},
	},
	Validate: func(v Values) error {
		if strings.TrimSpace(v.String("tenant")) == "" {
			return InvalidMsg("tenant_required", "tenant is required: a tenant ID or domain, or common, organizations or consumers")
		}
		return validateClient(v)
	},
}

func validateClient(v Values) error {
	if strings.TrimSpace(v.String("client_id")) != "" && v.String("client_secret") == "" {
		return InvalidMsg("client_secret_required", "client_secret is required with client_id")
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

// Who may create organizations.
const (
	OrgCreationEveryone = "everyone"
	OrgCreationAdmins   = "admins"
	OrgCreationNobody   = "nobody"
)

// Organizations says who may create organizations: everyone, instance
// administrators only, or nobody, when users join by invitation only.
var Organizations = Group{
	Name: GroupOrganizations,
	Lock: []string{"RUALENS_ALLOW_ORG_CREATION"},
	Fields: []Field{
		{Name: "creation", Env: "RUALENS_ALLOW_ORG_CREATION", Default: OrgCreationEveryone, FromEnv: parseOrgCreation},
	},
	Validate: func(v Values) error {
		switch v.String("creation") {
		case OrgCreationEveryone, OrgCreationAdmins, OrgCreationNobody:
			return nil
		}
		return Invalid("creation must be everyone, admins or nobody")
	},
}

// parseOrgCreation reads RUALENS_ALLOW_ORG_CREATION: true and false, as
// before, or one of the modes.
func parseOrgCreation(raw string) (any, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if b, err := strconv.ParseBool(raw); err == nil {
		if b {
			return OrgCreationEveryone, nil
		}
		return OrgCreationNobody, nil
	}
	switch raw {
	case OrgCreationEveryone, OrgCreationAdmins, OrgCreationNobody:
		return raw, nil
	}
	return nil, errors.New("must be true, false, everyone, admins or nobody")
}

// OrgCreation returns who may create organizations: OrgCreationEveryone,
// OrgCreationAdmins or OrgCreationNobody.
func (s *Store) OrgCreation(ctx context.Context) (string, error) {
	st, err := s.Get(ctx, GroupOrganizations)
	if err != nil {
		return "", err
	}
	return st.Values.String("creation"), nil
}

// Who may create an account on the login pages of the bundled Zitadel.
const (
	RegistrationOpen    = "open"
	RegistrationInvited = "invited"
	RegistrationClosed  = "closed"
)

// Registration says who may sign up on the login pages of the bundled
// Zitadel: anyone, only email addresses with a pending invitation, or
// nobody, when administrators create the accounts in the Zitadel console.
var Registration = Group{
	Name: GroupRegistration,
	Lock: []string{"RUALENS_REGISTRATION"},
	Fields: []Field{
		{Name: "mode", Env: "RUALENS_REGISTRATION", Default: RegistrationOpen, FromEnv: parseRegistration},
	},
	Validate: func(v Values) error {
		if _, err := parseRegistration(v.String("mode")); err != nil {
			return Invalid("mode %s", err)
		}
		return nil
	},
}

func parseRegistration(raw string) (any, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	switch raw {
	case RegistrationOpen, RegistrationInvited, RegistrationClosed:
		return raw, nil
	}
	return nil, errors.New("must be open, invited or closed")
}

// RegistrationMode returns who may sign up: RegistrationOpen,
// RegistrationInvited or RegistrationClosed.
func (s *Store) RegistrationMode(ctx context.Context) (string, error) {
	st, err := s.Get(ctx, GroupRegistration)
	if err != nil {
		return "", err
	}
	return st.Values.String("mode"), nil
}

// Language is the language of emails to users and channels without one.
var Language = Group{
	Name:   GroupLanguage,
	Lock:   []string{"RUALENS_DEFAULT_LOCALE"},
	Fields: []Field{{Name: "default", Env: "RUALENS_DEFAULT_LOCALE", Default: locale.Default}},
	Validate: func(v Values) error {
		if _, ok := locale.Match(v.String("default")); !ok {
			return Invalid("default must be one of %s", strings.Join(locale.Supported, ", "))
		}
		return nil
	},
}

// DefaultLocale returns the language of emails to users and channels
// without one.
func (s *Store) DefaultLocale(ctx context.Context) (string, error) {
	st, err := s.Get(ctx, GroupLanguage)
	if err != nil {
		return "", err
	}
	l, _ := locale.Match(st.Values.String("default"))
	return l, nil
}

// defaultRetentionDays is how long new organizations keep each kind of data
// unless set otherwise.
const defaultRetentionDays = 365

// retentionFields maps the fields of Retention to the settings of an
// organization, with their minimum.
var retentionFields = []struct {
	name, env string
	min       int
	v         func(*retention.Settings) **int
}{
	{"aggregate_days", "RUALENS_RETENTION_AGGREGATE_DAYS", retention.MinDays, func(s *retention.Settings) **int { return &s.AggregateDays }},
	{"forensic_days", "RUALENS_RETENTION_FORENSIC_DAYS", retention.MinDays, func(s *retention.Settings) **int { return &s.ForensicDays }},
	{"raw_days", "RUALENS_RETENTION_RAW_DAYS", retention.MinRawDays, func(s *retention.Settings) **int { return &s.RawDays }},
	{"stats_days", "RUALENS_RETENTION_STATS_DAYS", retention.MinDays, func(s *retention.Settings) **int { return &s.StatsDays }},
	{"audit_days", "RUALENS_RETENTION_AUDIT_DAYS", retention.MinDays, func(s *retention.Settings) **int { return &s.AuditDays }},
}

// Retention is the data retention given to new organizations, in days; 0
// keeps data forever. The audit log of the instance follows audit_days.
var Retention = func() Group {
	g := Group{Name: GroupRetention, Validate: validateRetention}
	for _, f := range retentionFields {
		g.Lock = append(g.Lock, f.env)
		g.Fields = append(g.Fields, Field{Name: f.name, Env: f.env, Kind: Int, Default: defaultRetentionDays})
	}
	return g
}()

func validateRetention(v Values) error {
	for _, f := range retentionFields {
		if n := v.Int(f.name); n != 0 && (n < f.min || n > retention.MaxDays) {
			return InvalidMsg("retention_days_range", "{field} must be between {min} and {max} days, or 0 to keep forever",
				"field", f.name, "min", f.min, "max", retention.MaxDays)
		}
	}
	return nil
}

// RetentionDefaults returns the retention given to new organizations.
func (s *Store) RetentionDefaults(ctx context.Context) (retention.Settings, error) {
	var out retention.Settings
	st, err := s.Get(ctx, GroupRetention)
	if err != nil {
		return out, err
	}
	for _, f := range retentionFields {
		if n := st.Values.Int(f.name); n != 0 {
			*f.v(&out) = &n
		}
	}
	return out, nil
}

// maxUploadMB bounds the upload size an administrator can set.
const maxUploadMB = 1024

// Uploads bounds the size of the report files uploaded through the API.
var Uploads = Group{
	Name:   GroupUploads,
	Lock:   []string{"RUALENS_MAX_UPLOAD_MB"},
	Fields: []Field{{Name: "max_mb", Env: "RUALENS_MAX_UPLOAD_MB", Kind: Int, Default: 25}},
	Validate: func(v Values) error {
		if n := v.Int("max_mb"); n < 1 || n > maxUploadMB {
			return InvalidMsg("max_upload_range", "max_mb must be between 1 and {max}", "max", maxUploadMB)
		}
		return nil
	},
}

// MaxUploadBytes returns the largest upload the API accepts.
func (s *Store) MaxUploadBytes(ctx context.Context) (int64, error) {
	st, err := s.Get(ctx, GroupUploads)
	if err != nil {
		return 0, err
	}
	return int64(st.Values.Int("max_mb")) << 20, nil
}

// LocaleFunc returns DefaultLocale as a function without context or error,
// for renderers: on an error it logs it and returns the built-in default.
func (s *Store) LocaleFunc() func() string {
	return func() string {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		l, err := s.DefaultLocale(ctx)
		if err != nil {
			slog.Warn("default language of emails", "error", err)
			return locale.Default
		}
		return l
	}
}
