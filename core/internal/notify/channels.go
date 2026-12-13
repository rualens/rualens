package notify

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strings"

	"github.com/rualens/rualens/core/internal/apimsg"
	"github.com/rualens/rualens/core/internal/locale"
)

// Notification channel kinds.
const (
	ChannelEmail   = "email"
	ChannelWebhook = "webhook"
)

const (
	maxRecipients        = 20
	maxWebhookURL        = 2048
	minWebhookSecret     = 16
	maxWebhookSecret     = 256
	maxChannelConfigSize = 16 << 10
)

// EmailConfig holds the settings of an email channel.
type EmailConfig struct {
	Recipients []string `json:"recipients"`
	// Digest opts the channel in to the weekly digest.
	Digest bool `json:"digest,omitempty"`
	// Language of the channel's emails, a language of locale.Supported;
	// empty for the default language of the instance.
	Language string `json:"language,omitempty"`
}

// WebhookConfig holds the non-secret settings of a webhook channel.
type WebhookConfig struct {
	URL string `json:"url"`
}

// WebhookSecret holds the credentials of a webhook channel.
type WebhookSecret struct {
	// SigningSecret is the HMAC key used to sign deliveries.
	SigningSecret string `json:"signing_secret"`
}

// ValidateChannel checks a channel configuration before it is stored and
// returns it normalized. secret may be nil when updating a channel without
// changing its credentials.
func ValidateChannel(kind string, config, secret json.RawMessage) (json.RawMessage, error) {
	if len(config) > maxChannelConfigSize {
		return nil, errors.New("config is too large")
	}
	switch kind {
	case ChannelEmail:
		return validateEmail(config, secret)
	case ChannelWebhook:
		return validateWebhook(config, secret)
	case ChannelSlack, ChannelTeams, ChannelDiscord:
		return validateChat(kind, config, secret)
	}
	return nil, fmt.Errorf("unknown channel kind %q", kind)
}

func validateEmail(config, secret json.RawMessage) (json.RawMessage, error) {
	var cfg EmailConfig
	if err := decodeStrict(config, &cfg); err != nil {
		return nil, fmt.Errorf("invalid email configuration: %w", err)
	}
	if secret != nil && !isEmptyObject(secret) {
		return nil, errors.New("email channels have no secret")
	}
	if len(cfg.Recipients) == 0 {
		return nil, apimsg.New("recipients_required", "at least one recipient is required")
	}
	if len(cfg.Recipients) > maxRecipients {
		return nil, apimsg.New("recipients_too_many", "at most {max} recipients are allowed", "max", maxRecipients)
	}
	seen := map[string]bool{}
	recipients := make([]string, 0, len(cfg.Recipients))
	for _, r := range cfg.Recipients {
		a, err := mail.ParseAddress(strings.TrimSpace(r))
		if err != nil {
			return nil, apimsg.New("recipient_invalid", "invalid recipient {recipient}", "recipient", r)
		}
		key := strings.ToLower(a.Address)
		if !seen[key] {
			seen[key] = true
			recipients = append(recipients, a.Address)
		}
	}
	lang := ""
	if cfg.Language != "" {
		l, ok := locale.Match(cfg.Language)
		if !ok {
			return nil, fmt.Errorf("language must be one of %s", strings.Join(locale.Supported, ", "))
		}
		lang = l
	}
	return json.Marshal(EmailConfig{Recipients: recipients, Digest: cfg.Digest, Language: lang})
}

func validateWebhook(config, secret json.RawMessage) (json.RawMessage, error) {
	var cfg WebhookConfig
	if err := decodeStrict(config, &cfg); err != nil {
		return nil, fmt.Errorf("invalid webhook configuration: %w", err)
	}
	cfg.URL = strings.TrimSpace(cfg.URL)
	if cfg.URL == "" {
		return nil, apimsg.New("url_required", "url is required")
	}
	if len(cfg.URL) > maxWebhookURL {
		return nil, apimsg.New("url_too_long", "url is too long")
	}
	u, err := url.Parse(cfg.URL)
	switch {
	case err != nil:
		return nil, apimsg.New("url_invalid", "url is invalid")
	case u.Scheme != "https" && u.Scheme != "http":
		return nil, apimsg.New("url_scheme", "url must use http or https")
	case u.Hostname() == "":
		return nil, apimsg.New("url_no_host", "url must include a host")
	case u.User != nil:
		return nil, apimsg.New("url_credentials", "url must not include credentials")
	case u.Fragment != "":
		return nil, apimsg.New("url_fragment", "url must not include a fragment")
	}
	if secret != nil {
		var sec WebhookSecret
		if err := decodeStrict(secret, &sec); err != nil {
			return nil, fmt.Errorf("invalid webhook secret: %w", err)
		}
		if n := len(sec.SigningSecret); n < minWebhookSecret || n > maxWebhookSecret {
			return nil, apimsg.New("signing_secret_length", "signing_secret must be between {min} and {max} characters", "min", minWebhookSecret, "max", maxWebhookSecret)
		}
	}
	return json.Marshal(cfg)
}

// NewWebhookSecret returns a random signing secret for a webhook channel.
func NewWebhookSecret() WebhookSecret {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return WebhookSecret{SigningSecret: hex.EncodeToString(b)}
}

func decodeStrict(data json.RawMessage, v any) error {
	if len(data) == 0 {
		data = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func isEmptyObject(data json.RawMessage) bool {
	var m map[string]any
	return json.Unmarshal(data, &m) == nil && len(m) == 0
}

// WebhookTarget returns the URL and signing secret of a webhook channel from
// its stored configuration and decrypted secret.
func WebhookTarget(config, secret json.RawMessage) (url, signingSecret string, err error) {
	var cfg WebhookConfig
	var sec WebhookSecret
	if err := json.Unmarshal(config, &cfg); err != nil {
		return "", "", fmt.Errorf("notify: invalid webhook configuration: %w", err)
	}
	if err := json.Unmarshal(secret, &sec); err != nil {
		return "", "", fmt.Errorf("notify: invalid webhook secret: %w", err)
	}
	if cfg.URL == "" || sec.SigningSecret == "" {
		return "", "", errors.New("notify: incomplete webhook channel")
	}
	return cfg.URL, sec.SigningSecret, nil
}
