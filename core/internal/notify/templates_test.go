package notify

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestRenderTest(t *testing.T) {
	if msg, err := NewRenderer("", "en").Render("test", "", nil, nil); err != nil || !strings.Contains(msg.HTML, `<html lang="en">`) {
		t.Errorf("HTML lang: %v\n%s", err, msg.HTML)
	}
	msg, err := NewRenderer("https://dmarc.example.com", "en").Render("test", "", []string{"a@example.com"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "RuaLens test email" {
		t.Errorf("Subject = %q", msg.Subject)
	}
	if len(msg.To) != 1 || msg.To[0] != "a@example.com" {
		t.Errorf("To = %v", msg.To)
	}
	for _, body := range []string{msg.Text, msg.HTML} {
		if !strings.Contains(body, "outgoing email is configured correctly") {
			t.Errorf("body misses content:\n%s", body)
		}
		if !strings.Contains(body, "https://dmarc.example.com") {
			t.Errorf("body misses layout footer:\n%s", body)
		}
	}
	if !strings.HasPrefix(msg.HTML, "<!doctype html>") {
		t.Errorf("HTML is not wrapped in the layout:\n%s", msg.HTML)
	}
}

func TestRenderUnknown(t *testing.T) {
	if _, err := NewRenderer("", "en").Render("nope", "", nil, nil); err == nil {
		t.Fatal("Render of unknown template succeeded")
	}
}

func TestRenderEscapesHTML(t *testing.T) {
	fsys := fstest.MapFS{
		"templates/layout.txt":  {Data: []byte(`{{template "content" .}}`)},
		"templates/layout.html": {Data: []byte(`<p>{{template "content" .}}</p>`)},
		"templates/hi.txt":      {Data: []byte("{{define \"subject\"}}Hi\n  {{.Data.Name}}{{end}}{{define \"content\"}}Hi {{.Data.Name}}{{end}}")},
		"templates/hi.html":     {Data: []byte(`{{define "content"}}Hi {{.Data.Name}}{{end}}`)},
	}
	parsed, err := parseTemplates(fsys)
	if err != nil {
		t.Fatal(err)
	}
	saved := emails
	emails = parsed
	t.Cleanup(func() { emails = saved })

	msg, err := NewRenderer("", "en").Render("hi", "", nil, map[string]string{"Name": "<b>Bob</b>"})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "Hi <b>Bob</b>" {
		t.Errorf("Subject = %q", msg.Subject)
	}
	if msg.Text != "Hi <b>Bob</b>" {
		t.Errorf("Text = %q", msg.Text)
	}
	if msg.HTML != "<p>Hi &lt;b&gt;Bob&lt;/b&gt;</p>" {
		t.Errorf("HTML = %q", msg.HTML)
	}
}

func TestParseTemplatesMissingHTML(t *testing.T) {
	fsys := fstest.MapFS{
		"templates/layout.txt":  {Data: []byte(`{{template "content" .}}`)},
		"templates/layout.html": {Data: []byte(`{{template "content" .}}`)},
		"templates/hi.txt":      {Data: []byte(`{{define "subject"}}Hi{{end}}{{define "content"}}Hi{{end}}`)},
	}
	if _, err := parseTemplates(fsys); err == nil {
		t.Fatal("parseTemplates succeeded without hi.html")
	}
}

func TestRenderChannelTest(t *testing.T) {
	msg, err := NewRenderer("", "en").Render("channel_test", "", []string{"a@example.com"}, map[string]string{"Channel": "Ops <team>"})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "RuaLens test notification" {
		t.Errorf("Subject = %q", msg.Subject)
	}
	if !strings.Contains(msg.Text, "“Ops <team>” channel") {
		t.Errorf("text misses channel name:\n%s", msg.Text)
	}
	if !strings.Contains(msg.HTML, "Ops &lt;team&gt;") {
		t.Errorf("HTML misses escaped channel name:\n%s", msg.HTML)
	}
}

func TestRenderInvitation(t *testing.T) {
	data := map[string]string{"Org": "Acme <ops>", "Inviter": "Alice", "Role": "admin", "Email": "bob@example.com", "Days": "7"}
	msg, err := NewRenderer("https://dmarc.example.com", "en").Render("invitation", "", []string{"bob@example.com"}, data)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "Alice invited you to Acme <ops> on RuaLens" {
		t.Errorf("Subject = %q", msg.Subject)
	}
	for _, want := range []string{"Alice invited you", "Acme <ops> organization", "admin role", "bob@example.com", "https://dmarc.example.com", "expires in 7 days"} {
		if !strings.Contains(msg.Text, want) {
			t.Errorf("text misses %q:\n%s", want, msg.Text)
		}
	}
	if !strings.Contains(msg.HTML, "Acme &lt;ops&gt;") || !strings.Contains(msg.HTML, `href="https://dmarc.example.com"`) {
		t.Errorf("HTML misses escaped org or link:\n%s", msg.HTML)
	}

	data["Inviter"] = ""
	msg, err = NewRenderer("", "en").Render("invitation", "", nil, data)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "You are invited to Acme <ops> on RuaLens" || !strings.Contains(msg.Text, "You have been invited") {
		t.Errorf("without inviter: Subject = %q, text:\n%s", msg.Subject, msg.Text)
	}
}

func TestRenderAlert(t *testing.T) {
	data := map[string]string{"Org": "Acme", "State": "open", "Summary": "Pass rate of <example.com> dropped",
		"URL": "https://dmarc.example.com/o/1/alerts", "OpenedAt": "2026-11-12 09:00 UTC"}
	msg, err := NewRenderer("https://dmarc.example.com", "en").Render("alert", "", []string{"ops@example.com"}, data)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "Alert: Pass rate of <example.com> dropped" {
		t.Errorf("Subject = %q", msg.Subject)
	}
	if !strings.Contains(msg.Text, "opened in Acme") || !strings.Contains(msg.Text, "Opened at 2026-11-12 09:00 UTC") {
		t.Errorf("text:\n%s", msg.Text)
	}
	if !strings.Contains(msg.HTML, "&lt;example.com&gt;") || !strings.Contains(msg.HTML, `href="https://dmarc.example.com/o/1/alerts"`) {
		t.Errorf("HTML:\n%s", msg.HTML)
	}

	data["State"], data["ResolvedAt"] = "resolved", "2026-11-13 10:00 UTC"
	msg, err = NewRenderer("", "en").Render("alert", "", nil, data)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "Resolved: Pass rate of <example.com> dropped" ||
		!strings.Contains(msg.Text, "to 2026-11-13 10:00 UTC") {
		t.Errorf("resolved: Subject = %q, text:\n%s", msg.Subject, msg.Text)
	}
}
