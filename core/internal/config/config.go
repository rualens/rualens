// Package config loads runtime configuration from environment variables.
package config

import (
	"encoding/base64"
	"fmt"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/rualens/rualens/core/internal/locale"
	"github.com/rualens/rualens/core/internal/retention"
)

type Config struct {
	// DatabaseURL is a PostgreSQL connection string.
	DatabaseURL string
	// RedisURL is used by the job queue, e.g. redis://redis:6379/0.
	RedisURL string
	// EncryptionKey (32 bytes) encrypts source credentials at rest.
	EncryptionKey []byte

	// ListenAddr is the HTTP listen address of the API.
	ListenAddr string
	// PublicURL is the externally visible base URL of the web UI.
	PublicURL string
	// AutoMigrate applies database migrations on startup.
	AutoMigrate bool

	OIDC  OIDCConfig
	SMTP  SMTPConfig
	OAuth OAuthConfig
	// IdPs are offered on the login page of the bundled Zitadel.
	IdPs IdPConfig

	// AllowOrgCreation lets any authenticated user create organizations.
	AllowOrgCreation bool
	// AdminEmail is the verified email of the user who is always an instance
	// administrator; empty for none.
	AdminEmail string
	// DefaultLocale is the language of emails to users without a preference.
	DefaultLocale string
	// WebhookAllowPrivate allows webhook deliveries to private, loopback and
	// link-local addresses.
	WebhookAllowPrivate bool

	// GeoIP databases in MaxMind DB format (optional).
	GeoIPCountryDB string
	GeoIPASNDB     string

	WorkerConcurrency int
	SchedulerInterval time.Duration
	// AlertInterval is how often each organization's alert rules run.
	AlertInterval time.Duration
	// DNSCheckInterval is how often each domain's DNS records are checked.
	DNSCheckInterval time.Duration
	MaxUploadBytes   int64
	// Retention is the data retention given to new organizations.
	Retention retention.Settings

	LogLevel  string
	LogFormat string
}

type OIDCConfig struct {
	// Issuer is the OIDC issuer URL, e.g. https://auth.example.com.
	Issuer string
	// InternalURL optionally routes requests for the issuer through a private
	// address (e.g. http://zitadel-api:8080 inside Docker Compose).
	InternalURL string
	// ClientID of the public (PKCE) client used by the web UI. When empty, it
	// is read from the settings table (written by bootstrap-zitadel).
	ClientID string
	// Audiences accepted in access tokens, in addition to ClientID.
	Audiences []string
	// Scopes requested by the web UI.
	Scopes string
	// TrustEmail treats emails as verified when the provider does not send
	// email_verified (e.g. Entra ID).
	TrustEmail bool
	// GroupsClaim names the claim (or dotted path) with the user's groups,
	// which grant memberships through group mappings.
	GroupsClaim string
}

// OAuthConfig holds the OAuth clients used by mailbox connectors. A provider
// is available only when its client id and secret are set.
type OAuthConfig struct {
	GoogleClientID        string
	GoogleClientSecret    string
	MicrosoftClientID     string
	MicrosoftClientSecret string
	// MicrosoftTenant is a tenant id or domain, or "common", "organizations"
	// or "consumers".
	MicrosoftTenant string
}

// IdPConfig holds the external identity providers of the bundled Zitadel. A
// provider is configured when its client id is set.
type IdPConfig struct {
	GoogleClientID     string
	GoogleClientSecret string

	EntraTenantID     string
	EntraClientID     string
	EntraClientSecret string

	OIDCName         string
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCScopes       []string

	// Only disables username and password login when a provider is set.
	Only bool
	// GroupsClaim names the claim (or dotted path) with the groups in the
	// data the providers send to Zitadel; the API forwards them.
	GroupsClaim string
}

// SMTP TLS modes.
const (
	SMTPStartTLS = "starttls"
	SMTPTLS      = "tls"
	SMTPNoTLS    = "none"
)

// SMTPConfig configures outgoing email. Email features are disabled when Host
// is empty.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	// From is the sender address, optionally with a display name, e.g.
	// "RuaLens <dmarc@example.com>".
	From *mail.Address
	// TLS is one of SMTPStartTLS, SMTPTLS or SMTPNoTLS.
	TLS string
}

// Enabled reports whether outgoing email is configured.
func (c SMTPConfig) Enabled() bool { return c.Host != "" }

// Load reads the configuration from the environment.
func Load() (*Config, error) {
	c := &Config{
		DatabaseURL:         env("RUALENS_DATABASE_URL", "postgres://rualens:rualens@localhost:5432/rualens?sslmode=disable"),
		RedisURL:            env("RUALENS_REDIS_URL", "redis://localhost:6379/0"),
		ListenAddr:          env("RUALENS_LISTEN_ADDR", ":8000"),
		PublicURL:           strings.TrimRight(env("RUALENS_PUBLIC_URL", "http://localhost:8080"), "/"),
		AutoMigrate:         envBool("RUALENS_AUTO_MIGRATE", true),
		AllowOrgCreation:    envBool("RUALENS_ALLOW_ORG_CREATION", true),
		AdminEmail:          strings.TrimSpace(os.Getenv("RUALENS_ADMIN_EMAIL")),
		DefaultLocale:       env("RUALENS_DEFAULT_LOCALE", locale.Default),
		WebhookAllowPrivate: envBool("RUALENS_WEBHOOK_ALLOW_PRIVATE", false),
		GeoIPCountryDB:      os.Getenv("RUALENS_GEOIP_COUNTRY_DB"),
		GeoIPASNDB:          os.Getenv("RUALENS_GEOIP_ASN_DB"),
		WorkerConcurrency:   envInt("RUALENS_WORKER_CONCURRENCY", 10),
		SchedulerInterval:   envDuration("RUALENS_SCHEDULER_INTERVAL", 30*time.Second),
		AlertInterval:       envDuration("RUALENS_ALERT_INTERVAL", time.Hour),
		DNSCheckInterval:    envDuration("RUALENS_DNS_CHECK_INTERVAL", 6*time.Hour),
		MaxUploadBytes:      int64(envInt("RUALENS_MAX_UPLOAD_MB", 25)) << 20,
		LogLevel:            env("RUALENS_LOG_LEVEL", "info"),
		LogFormat:           env("RUALENS_LOG_FORMAT", "json"),
		OIDC: OIDCConfig{
			Issuer:      strings.TrimRight(os.Getenv("RUALENS_OIDC_ISSUER"), "/"),
			InternalURL: strings.TrimRight(os.Getenv("RUALENS_OIDC_INTERNAL_URL"), "/"),
			ClientID:    os.Getenv("RUALENS_OIDC_CLIENT_ID"),
			Audiences:   splitList(os.Getenv("RUALENS_OIDC_AUDIENCES")),
			Scopes:      env("RUALENS_OIDC_SCOPES", "openid profile email"),
			TrustEmail:  envBool("RUALENS_OIDC_TRUST_EMAIL", false),
			GroupsClaim: env("RUALENS_OIDC_GROUPS_CLAIM", "groups"),
		},
		IdPs: IdPConfig{
			GoogleClientID:     os.Getenv("RUALENS_IDP_GOOGLE_CLIENT_ID"),
			GoogleClientSecret: os.Getenv("RUALENS_IDP_GOOGLE_CLIENT_SECRET"),
			EntraTenantID:      os.Getenv("RUALENS_IDP_ENTRA_TENANT_ID"),
			EntraClientID:      os.Getenv("RUALENS_IDP_ENTRA_CLIENT_ID"),
			EntraClientSecret:  os.Getenv("RUALENS_IDP_ENTRA_CLIENT_SECRET"),
			OIDCName:           env("RUALENS_IDP_OIDC_NAME", "Single sign-on"),
			OIDCIssuer:         strings.TrimRight(os.Getenv("RUALENS_IDP_OIDC_ISSUER"), "/"),
			OIDCClientID:       os.Getenv("RUALENS_IDP_OIDC_CLIENT_ID"),
			OIDCClientSecret:   os.Getenv("RUALENS_IDP_OIDC_CLIENT_SECRET"),
			OIDCScopes:         strings.Fields(env("RUALENS_IDP_OIDC_SCOPES", "openid profile email")),
			Only:               envBool("RUALENS_IDP_ONLY", false),
			GroupsClaim:        env("RUALENS_IDP_GROUPS_CLAIM", "groups"),
		},
		OAuth: OAuthConfig{
			GoogleClientID:        os.Getenv("RUALENS_GOOGLE_CLIENT_ID"),
			GoogleClientSecret:    os.Getenv("RUALENS_GOOGLE_CLIENT_SECRET"),
			MicrosoftClientID:     os.Getenv("RUALENS_MICROSOFT_CLIENT_ID"),
			MicrosoftClientSecret: os.Getenv("RUALENS_MICROSOFT_CLIENT_SECRET"),
			MicrosoftTenant:       env("RUALENS_MICROSOFT_TENANT", "common"),
		},
	}

	if key := os.Getenv("RUALENS_ENCRYPTION_KEY"); key != "" {
		b, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(b) != 32 {
			return nil, fmt.Errorf("config: RUALENS_ENCRYPTION_KEY must be 32 bytes, base64 encoded (generate with: openssl rand -base64 32)")
		}
		c.EncryptionKey = b
	}
	ret, err := loadRetention()
	if err != nil {
		return nil, err
	}
	c.Retention = ret
	if c.AdminEmail != "" {
		if a, err := mail.ParseAddress(c.AdminEmail); err != nil || a.Address != c.AdminEmail {
			return nil, fmt.Errorf("config: RUALENS_ADMIN_EMAIL must be an email address")
		}
	}
	l, ok := locale.Match(c.DefaultLocale)
	if !ok {
		return nil, fmt.Errorf("config: RUALENS_DEFAULT_LOCALE must be one of %s", strings.Join(locale.Supported, ", "))
	}
	c.DefaultLocale = l
	if c.AlertInterval < time.Minute {
		return nil, fmt.Errorf("config: RUALENS_ALERT_INTERVAL must be at least 1m")
	}
	if c.DNSCheckInterval < 10*time.Minute {
		return nil, fmt.Errorf("config: RUALENS_DNS_CHECK_INTERVAL must be at least 10m")
	}
	smtp, err := loadSMTP()
	if err != nil {
		return nil, err
	}
	c.SMTP = smtp
	return c, nil
}

// defaultRetentionDays is how long new organizations keep each kind of data
// unless the variable is set.
const defaultRetentionDays = 365

// loadRetention reads the retention defaults of new organizations: unset
// keeps data a year, 0 keeps it forever.
func loadRetention() (retention.Settings, error) {
	days := func(key string) (*int, error) {
		v := os.Getenv(key)
		if v == "" {
			return new(defaultRetentionDays), nil
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("config: %s must be a number of days", key)
		}
		if n == 0 {
			return nil, nil
		}
		return &n, nil
	}
	var (
		s   retention.Settings
		err error
	)
	for _, f := range []struct {
		key string
		v   **int
	}{
		{"RUALENS_RETENTION_AGGREGATE_DAYS", &s.AggregateDays},
		{"RUALENS_RETENTION_FORENSIC_DAYS", &s.ForensicDays},
		{"RUALENS_RETENTION_RAW_DAYS", &s.RawDays},
		{"RUALENS_RETENTION_STATS_DAYS", &s.StatsDays},
		{"RUALENS_RETENTION_AUDIT_DAYS", &s.AuditDays},
	} {
		if *f.v, err = days(f.key); err != nil {
			return s, err
		}
	}
	if err := s.Validate(); err != nil {
		return s, fmt.Errorf("config: RUALENS_RETENTION_*: %w", err)
	}
	return s, nil
}

func loadSMTP() (SMTPConfig, error) {
	c := SMTPConfig{
		Host:     os.Getenv("RUALENS_SMTP_HOST"),
		Username: os.Getenv("RUALENS_SMTP_USERNAME"),
		Password: os.Getenv("RUALENS_SMTP_PASSWORD"),
		TLS:      strings.ToLower(env("RUALENS_SMTP_TLS", SMTPStartTLS)),
	}
	if c.Host == "" {
		return SMTPConfig{}, nil
	}
	defaultPort := 587
	switch c.TLS {
	case SMTPStartTLS:
	case SMTPTLS:
		defaultPort = 465
	case SMTPNoTLS:
		defaultPort = 25
	default:
		return SMTPConfig{}, fmt.Errorf("config: RUALENS_SMTP_TLS must be starttls, tls or none")
	}
	c.Port = defaultPort
	if v := os.Getenv("RUALENS_SMTP_PORT"); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			return SMTPConfig{}, fmt.Errorf("config: RUALENS_SMTP_PORT must be a port number")
		}
		c.Port = port
	}
	from, err := mail.ParseAddress(os.Getenv("RUALENS_SMTP_FROM"))
	if err != nil {
		return SMTPConfig{}, fmt.Errorf("config: RUALENS_SMTP_FROM must be an email address when RUALENS_SMTP_HOST is set: %w", err)
	}
	c.From = from
	return c, nil
}

// Validate checks that every configured provider is complete.
func (c IdPConfig) Validate() error {
	switch {
	case c.GoogleClientID != "" && c.GoogleClientSecret == "":
		return fmt.Errorf("config: RUALENS_IDP_GOOGLE_CLIENT_SECRET is required with RUALENS_IDP_GOOGLE_CLIENT_ID")
	case c.EntraClientID != "" && c.EntraClientSecret == "":
		return fmt.Errorf("config: RUALENS_IDP_ENTRA_CLIENT_SECRET is required with RUALENS_IDP_ENTRA_CLIENT_ID")
	case c.OIDCClientID != "" && (c.OIDCClientSecret == "" || c.OIDCIssuer == ""):
		return fmt.Errorf("config: RUALENS_IDP_OIDC_ISSUER and RUALENS_IDP_OIDC_CLIENT_SECRET are required with RUALENS_IDP_OIDC_CLIENT_ID")
	}
	return nil
}

// RequireEncryptionKey returns an error when no encryption key is configured.
func (c *Config) RequireEncryptionKey() error {
	if len(c.EncryptionKey) == 0 {
		return fmt.Errorf("config: RUALENS_ENCRYPTION_KEY is required (generate with: openssl rand -base64 32)")
	}
	return nil
}

// RequireOIDC returns an error when the OIDC issuer is not configured.
func (c *Config) RequireOIDC() error {
	if c.OIDC.Issuer == "" {
		return fmt.Errorf("config: RUALENS_OIDC_ISSUER is required")
	}
	return nil
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
