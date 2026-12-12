package notify

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChatBody(t *testing.T) {
	m := ChatMessage{
		Title: "DMARC pass rate of a.example dropped from 99% to <50%", Intro: "A new alert opened in Acme & Co:",
		Note: "Opened at Dec 12, 2026, 10:00 UTC.", URL: "https://dmarc.example.com/o/1/alerts?alert=2", Button: "View alerts",
		Tone: "critical",
	}
	decode := func(kind string) map[string]any {
		t.Helper()
		b, err := ChatBody(kind, m)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	slack := decode(ChannelSlack)
	section := slack["blocks"].([]any)[0].(map[string]any)["text"].(map[string]any)["text"].(string)
	if !strings.Contains(section, "Acme &amp; Co") || !strings.Contains(section, "*<"+m.URL+"|DMARC pass rate of a.example dropped from 99% to &lt;50%>*") {
		t.Errorf("slack section = %q", section)
	}
	if slack["text"] != m.Title || len(slack["blocks"].([]any)) != 2 {
		t.Errorf("slack = %v", slack)
	}

	discord := decode(ChannelDiscord)
	embed := discord["embeds"].([]any)[0].(map[string]any)
	if embed["title"] != m.Title || embed["url"] != m.URL || embed["color"] != float64(0xcf222e) ||
		embed["footer"].(map[string]any)["text"] != m.Note {
		t.Errorf("discord embed = %v", embed)
	}
	if parse := discord["allowed_mentions"].(map[string]any)["parse"].([]any); len(parse) != 0 {
		t.Errorf("discord mentions = %v", parse)
	}

	teams := decode(ChannelTeams)
	att := teams["attachments"].([]any)[0].(map[string]any)
	card := att["content"].(map[string]any)
	action := card["actions"].([]any)[0].(map[string]any)
	if att["contentType"] != "application/vnd.microsoft.card.adaptive" || action["url"] != m.URL || action["title"] != "View alerts" ||
		card["body"].([]any)[1].(map[string]any)["color"] != "Attention" {
		t.Errorf("teams card = %v", card)
	}

	// Without a link, Discord has no url and Teams no action.
	m.URL, m.Tone = "", ""
	if _, ok := decode(ChannelDiscord)["embeds"].([]any)[0].(map[string]any)["url"]; ok {
		t.Error("discord url without link")
	}
	if _, ok := decode(ChannelTeams)["attachments"].([]any)[0].(map[string]any)["content"].(map[string]any)["actions"]; ok {
		t.Error("teams action without link")
	}
	if _, err := ChatBody(ChannelEmail, m); err == nil {
		t.Error("email accepted as a chat kind")
	}
	if got := truncate("abcdef", 4); got != "abc…" {
		t.Errorf("truncate = %q", got)
	}
}
