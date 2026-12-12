package notify

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateChannel(t *testing.T) {
	secret := `{"signing_secret":"0123456789abcdef"}`
	tests := []struct {
		name    string
		kind    string
		config  string
		secret  string // empty means nil
		want    string // normalized config
		wantErr string
	}{
		{name: "email", kind: ChannelEmail, config: `{"recipients":[" Ops <OPS@example.com> ","ops@example.com","b@example.com"]}`,
			want: `{"recipients":["OPS@example.com","b@example.com"]}`},
		{name: "email digest", kind: ChannelEmail, config: `{"recipients":["a@example.com"],"digest":true}`,
			want: `{"recipients":["a@example.com"],"digest":true}`},
		{name: "email empty secret", kind: ChannelEmail, config: `{"recipients":["a@example.com"]}`, secret: `{}`,
			want: `{"recipients":["a@example.com"]}`},
		{name: "email language", kind: ChannelEmail, config: `{"recipients":["a@example.com"],"language":"EN"}`,
			want: `{"recipients":["a@example.com"],"language":"en"}`},
		{name: "email unsupported language", kind: ChannelEmail, config: `{"recipients":["a@example.com"],"language":"xx"}`,
			wantErr: "language must be one of en"},
		{name: "email no recipients", kind: ChannelEmail, config: `{"recipients":[]}`, wantErr: "at least one recipient"},
		{name: "email missing config", kind: ChannelEmail, config: ``, wantErr: "at least one recipient"},
		{name: "email invalid recipient", kind: ChannelEmail, config: `{"recipients":["nope"]}`, wantErr: "invalid recipient"},
		{name: "email too many", kind: ChannelEmail, config: `{"recipients":[` + strings.Repeat(`"a@example.com",`, 20) + `"b@example.com"]}`,
			wantErr: "at most 20"},
		{name: "email unknown field", kind: ChannelEmail, config: `{"to":["a@example.com"]}`, wantErr: "invalid email configuration"},
		{name: "email with secret", kind: ChannelEmail, config: `{"recipients":["a@example.com"]}`, secret: secret, wantErr: "no secret"},
		{name: "webhook", kind: ChannelWebhook, config: `{"url":" https://hooks.example.com/rualens?x=1 "}`, secret: secret,
			want: `{"url":"https://hooks.example.com/rualens?x=1"}`},
		{name: "webhook keeps secret", kind: ChannelWebhook, config: `{"url":"http://hooks.example.com"}`,
			want: `{"url":"http://hooks.example.com"}`},
		{name: "webhook no url", kind: ChannelWebhook, config: `{}`, secret: secret, wantErr: "url is required"},
		{name: "webhook scheme", kind: ChannelWebhook, config: `{"url":"ftp://example.com"}`, secret: secret, wantErr: "http or https"},
		{name: "webhook no host", kind: ChannelWebhook, config: `{"url":"https:///path"}`, secret: secret, wantErr: "host"},
		{name: "webhook credentials", kind: ChannelWebhook, config: `{"url":"https://u:p@example.com"}`, secret: secret, wantErr: "credentials"},
		{name: "webhook short secret", kind: ChannelWebhook, config: `{"url":"https://example.com"}`, secret: `{"signing_secret":"short"}`,
			wantErr: "signing_secret"},
		{name: "webhook missing secret", kind: ChannelWebhook, config: `{"url":"https://example.com"}`, secret: `{}`, wantErr: "signing_secret"},
		{name: "slack", kind: ChannelSlack, config: `{"language":"IT"}`, secret: `{"url":"https://hooks.slack.com/services/T0/B0/x"}`,
			want: `{"language":"it"}`},
		{name: "slack keeps secret", kind: ChannelSlack, config: `{}`, want: `{}`},
		{name: "slack other host", kind: ChannelSlack, config: `{}`, secret: `{"url":"https://evil.example/services/x"}`,
			wantErr: "incoming webhook URL of Slack"},
		{name: "slack http", kind: ChannelSlack, config: `{}`, secret: `{"url":"http://hooks.slack.com/services/x"}`,
			wantErr: "incoming webhook URL of Slack"},
		{name: "slack no url", kind: ChannelSlack, config: `{}`, secret: `{}`, wantErr: "url is required"},
		{name: "discord", kind: ChannelDiscord, config: `{}`, secret: `{"url":"https://discord.com/api/webhooks/1/abc"}`, want: `{}`},
		{name: "discord path", kind: ChannelDiscord, config: `{}`, secret: `{"url":"https://discord.com/channels/1"}`,
			wantErr: "incoming webhook URL of Discord"},
		{name: "teams workflow", kind: ChannelTeams, config: `{}`,
			secret: `{"url":"https://prod-01.westeurope.logic.azure.com:443/workflows/abc/triggers/manual/paths/invoke?sig=x"}`, want: `{}`},
		{name: "teams power platform", kind: ChannelTeams, config: `{}`,
			secret: `{"url":"https://default0.environment.api.powerplatform.com/powerautomate/automations/direct/workflows/x"}`, want: `{}`},
		{name: "teams other host", kind: ChannelTeams, config: `{}`, secret: `{"url":"https://logic.azure.com.evil.example/x"}`,
			wantErr: "incoming webhook URL of Microsoft Teams"},
		{name: "chat language", kind: ChannelDiscord, config: `{"language":"xx"}`, wantErr: "language must be one of"},
		{name: "unknown kind", kind: "sms", config: `{}`, wantErr: "unknown channel kind"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var sec json.RawMessage
			if tt.secret != "" {
				sec = json.RawMessage(tt.secret)
			}
			got, err := ValidateChannel(tt.kind, json.RawMessage(tt.config), sec)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("config = %s, want %s", got, tt.want)
			}
		})
	}
}
