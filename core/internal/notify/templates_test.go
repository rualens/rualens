package notify

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestRenderTest(t *testing.T) {
	msg, err := NewRenderer("https://dmarc.example.com").Render("test", []string{"a@example.com"}, nil)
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
	if _, err := NewRenderer("").Render("nope", nil, nil); err == nil {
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

	msg, err := NewRenderer("").Render("hi", nil, map[string]string{"Name": "<b>Bob</b>"})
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
	msg, err := NewRenderer("").Render("channel_test", []string{"a@example.com"}, map[string]string{"Channel": "Ops <team>"})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "RuaLens test notification" {
		t.Errorf("Subject = %q", msg.Subject)
	}
	if !strings.Contains(msg.Text, `"Ops <team>" channel`) {
		t.Errorf("text misses channel name:\n%s", msg.Text)
	}
	if !strings.Contains(msg.HTML, "Ops &lt;team&gt;") {
		t.Errorf("HTML misses escaped channel name:\n%s", msg.HTML)
	}
}
