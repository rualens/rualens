package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/rualens/rualens/core/internal/apimsg"
	"github.com/rualens/rualens/core/internal/locale"
)

// Chat channel kinds: incoming webhooks of chat services, which get
// messages formatted for each.
const (
	ChannelSlack   = "slack"
	ChannelTeams   = "teams"
	ChannelDiscord = "discord"
)

// IsChat reports whether kind is a chat channel kind.
func IsChat(kind string) bool {
	return kind == ChannelSlack || kind == ChannelTeams || kind == ChannelDiscord
}

// HasSecret reports whether channels of kind keep credentials: the signing
// secret of a webhook, the incoming webhook URL of a chat channel, which
// lets anyone who has it post to the channel.
func HasSecret(kind string) bool { return kind == ChannelWebhook || IsChat(kind) }

// ChatConfig holds the non-secret settings of a chat channel.
type ChatConfig struct {
	// Language of the channel's messages, a language of locale.Supported;
	// empty for the default language of the instance.
	Language string `json:"language,omitempty"`
}

// ChatSecret holds the incoming webhook URL of a chat channel.
type ChatSecret struct {
	URL string `json:"url"`
}

// chatHost reports whether host serves the incoming webhooks of kind.
func chatHost(kind, host, path string) bool {
	host = strings.ToLower(host)
	switch kind {
	case ChannelSlack:
		return (host == "hooks.slack.com" || host == "hooks.slack-gov.com") && strings.HasPrefix(path, "/services/")
	case ChannelDiscord:
		return (host == "discord.com" || host == "discordapp.com" || host == "ptb.discord.com" || host == "canary.discord.com") &&
			strings.HasPrefix(path, "/api/webhooks/")
	case ChannelTeams:
		// Workflows (Power Automate) webhooks, and the connectors
		// Microsoft is retiring.
		for _, suffix := range []string{".logic.azure.com", ".powerplatform.com", ".powerautomate.com", ".webhook.office.com"} {
			if strings.HasSuffix(host, suffix) {
				return true
			}
		}
	}
	return false
}

var chatNames = map[string]string{ChannelSlack: "Slack", ChannelTeams: "Microsoft Teams", ChannelDiscord: "Discord"}

func validateChat(kind string, config, secret json.RawMessage) (json.RawMessage, error) {
	var cfg ChatConfig
	if err := decodeStrict(config, &cfg); err != nil {
		return nil, fmt.Errorf("invalid %s configuration: %w", kind, err)
	}
	if cfg.Language != "" {
		l, ok := locale.Match(cfg.Language)
		if !ok {
			return nil, fmt.Errorf("language must be one of %s", strings.Join(locale.Supported, ", "))
		}
		cfg.Language = l
	}
	if secret != nil {
		var sec ChatSecret
		if err := decodeStrict(secret, &sec); err != nil {
			return nil, fmt.Errorf("invalid %s secret: %w", kind, err)
		}
		raw := strings.TrimSpace(sec.URL)
		u, err := url.Parse(raw)
		switch {
		case raw == "":
			return nil, apimsg.New("url_required", "url is required")
		case len(raw) > maxWebhookURL:
			return nil, apimsg.New("url_too_long", "url is too long")
		case err != nil || u.Scheme != "https" || u.User != nil || !chatHost(kind, u.Hostname(), u.Path):
			return nil, apimsg.New("chat_url_invalid", "url must be an incoming webhook URL of {service}", "service", chatNames[kind])
		}
	}
	return json.Marshal(cfg)
}

// ChatTarget returns the incoming webhook URL of a chat channel from its
// decrypted secret.
func ChatTarget(secret json.RawMessage) (string, error) {
	var sec ChatSecret
	if err := json.Unmarshal(secret, &sec); err != nil {
		return "", fmt.Errorf("notify: invalid chat secret: %w", err)
	}
	if sec.URL == "" {
		return "", errors.New("notify: incomplete chat channel")
	}
	return strings.TrimSpace(sec.URL), nil
}

// ChatLanguage returns the language of a chat channel's messages from its
// stored configuration, empty for the default.
func ChatLanguage(config json.RawMessage) string {
	var cfg ChatConfig
	_ = json.Unmarshal(config, &cfg)
	return cfg.Language
}

// ChatMessage is a notification for a chat channel, already in its
// language.
type ChatMessage struct {
	// Title is the first line, such as the summary of an alert.
	Title string
	// Intro says what happened, such as "A new alert opened in Acme:".
	Intro string
	// Note is a last line in small print, such as when the alert opened.
	Note string
	// URL and Button link to RuaLens; no link when URL is empty.
	URL, Button string
	// Tone colors the message: "critical", "good" or "" for neutral.
	Tone string
}

// Brand-neutral colors of the tones, as in the alert emails.
var chatColors = map[string]int{"critical": 0xcf222e, "good": 0x1a7f37, "": 0x6a737d}

// truncate cuts s to at most n characters, with an ellipsis.
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// slackEscape escapes the characters Slack's mrkdwn gives a meaning to.
func slackEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// ChatBody returns the JSON body that posts m to an incoming webhook of
// kind.
func ChatBody(kind string, m ChatMessage) ([]byte, error) {
	switch kind {
	case ChannelSlack:
		lines := []string{slackEscape(m.Intro), "*" + slackEscape(m.Title) + "*"}
		if m.URL != "" {
			lines[1] = "*<" + m.URL + "|" + slackEscape(m.Title) + ">*"
		}
		blocks := []map[string]any{{
			"type": "section",
			"text": map[string]any{"type": "mrkdwn", "text": truncate(strings.Join(lines, "\n"), 3000)},
		}}
		if m.Note != "" {
			blocks = append(blocks, map[string]any{
				"type":     "context",
				"elements": []map[string]any{{"type": "mrkdwn", "text": truncate(slackEscape(m.Note), 3000)}},
			})
		}
		return json.Marshal(map[string]any{"text": truncate(m.Title, 3000), "blocks": blocks, "unfurl_links": false})
	case ChannelDiscord:
		embed := map[string]any{
			"title":       truncate(m.Title, 256),
			"description": truncate(m.Intro, 4096),
			"color":       chatColors[m.Tone],
		}
		if m.URL != "" {
			embed["url"] = m.URL
		}
		if m.Note != "" {
			embed["footer"] = map[string]any{"text": truncate(m.Note, 2048)}
		}
		return json.Marshal(map[string]any{
			"username":         "RuaLens",
			"embeds":           []any{embed},
			"allowed_mentions": map[string]any{"parse": []string{}},
		})
	case ChannelTeams:
		color := map[string]string{"critical": "Attention", "good": "Good"}[m.Tone]
		if color == "" {
			color = "Default"
		}
		body := []map[string]any{
			{"type": "TextBlock", "text": m.Intro, "wrap": true, "isSubtle": true},
			{"type": "TextBlock", "text": m.Title, "wrap": true, "weight": "Bolder", "size": "Medium", "color": color},
		}
		if m.Note != "" {
			body = append(body, map[string]any{"type": "TextBlock", "text": m.Note, "wrap": true, "isSubtle": true, "size": "Small"})
		}
		card := map[string]any{
			"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
			"type":    "AdaptiveCard",
			"version": "1.4",
			"body":    body,
		}
		if m.URL != "" {
			card["actions"] = []map[string]any{{"type": "Action.OpenUrl", "title": m.Button, "url": m.URL}}
		}
		return json.Marshal(map[string]any{
			"type": "message",
			"attachments": []map[string]any{{
				"contentType": "application/vnd.microsoft.card.adaptive",
				"contentUrl":  nil,
				"content":     card,
			}},
		})
	}
	return nil, fmt.Errorf("notify: %q is not a chat channel kind", kind)
}
