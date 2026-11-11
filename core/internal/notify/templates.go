package notify

import (
	"bytes"
	"embed"
	"fmt"
	htmltemplate "html/template"
	"io/fs"
	"path"
	"strings"
	texttemplate "text/template"
)

// Each email is a pair of files in templates/: <name>.txt defines the
// "subject" and "content" blocks of the plain text version and <name>.html
// defines the "content" block of the HTML version. Both are wrapped in the
// shared layout.txt and layout.html.
//
//go:embed templates
var templateFS embed.FS

type emailTemplate struct {
	text *texttemplate.Template
	html *htmltemplate.Template
}

var emails = mustParseTemplates()

func mustParseTemplates() map[string]emailTemplate {
	t, err := parseTemplates(templateFS)
	if err != nil {
		panic(err)
	}
	return t
}

func parseTemplates(fsys fs.FS) (map[string]emailTemplate, error) {
	textLayout, err := texttemplate.ParseFS(fsys, "templates/layout.txt")
	if err != nil {
		return nil, fmt.Errorf("notify: parse text layout: %w", err)
	}
	htmlLayout, err := htmltemplate.ParseFS(fsys, "templates/layout.html")
	if err != nil {
		return nil, fmt.Errorf("notify: parse html layout: %w", err)
	}
	files, err := fs.Glob(fsys, "templates/*.txt")
	if err != nil {
		return nil, err
	}
	out := map[string]emailTemplate{}
	for _, f := range files {
		name := strings.TrimSuffix(path.Base(f), ".txt")
		if name == "layout" {
			continue
		}
		text, err := texttemplate.Must(textLayout.Clone()).ParseFS(fsys, f)
		if err != nil {
			return nil, fmt.Errorf("notify: parse %s: %w", f, err)
		}
		html, err := htmltemplate.Must(htmlLayout.Clone()).ParseFS(fsys, "templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("notify: parse %s.html: %w", name, err)
		}
		out[name] = emailTemplate{text: text, html: html}
	}
	return out, nil
}

// Renderer renders emails from the embedded templates.
type Renderer struct {
	publicURL string
}

// NewRenderer returns a renderer whose emails link to publicURL.
func NewRenderer(publicURL string) *Renderer {
	return &Renderer{publicURL: publicURL}
}

// layoutData is the root value of every template: email-specific values are
// under .Data.
type layoutData struct {
	PublicURL string
	Data      any
}

// Render renders the named email for the given recipients.
func (r *Renderer) Render(name string, to []string, data any) (Message, error) {
	t, ok := emails[name]
	if !ok {
		return Message{}, fmt.Errorf("notify: unknown email template %q", name)
	}
	d := layoutData{PublicURL: r.publicURL, Data: data}
	var subject, text, html bytes.Buffer
	if err := t.text.ExecuteTemplate(&subject, "subject", d); err != nil {
		return Message{}, fmt.Errorf("notify: render %s subject: %w", name, err)
	}
	if err := t.text.ExecuteTemplate(&text, "layout.txt", d); err != nil {
		return Message{}, fmt.Errorf("notify: render %s text: %w", name, err)
	}
	if err := t.html.ExecuteTemplate(&html, "layout.html", d); err != nil {
		return Message{}, fmt.Errorf("notify: render %s html: %w", name, err)
	}
	return Message{
		To:      to,
		Subject: strings.Join(strings.Fields(subject.String()), " "),
		Text:    text.String(),
		HTML:    html.String(),
	}, nil
}
