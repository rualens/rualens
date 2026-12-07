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

	"github.com/rualens/rualens/core/internal/locale"
)

// Each email is a pair of files in templates/: <name>.txt defines the
// "subject" and "content" blocks of the plain text version and <name>.html
// defines the "content" block of the HTML version. Both are wrapped in the
// shared layout.txt and layout.html. Templates take their text from the
// catalogs through the methods of Lang, called on the root value: {{$.T "key"
// "name" .Data.Name}}.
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
	// defaultLang returns the language of emails that name none.
	defaultLang func() string
}

// NewRenderer returns a renderer whose emails link to publicURL and are
// written in defaultLang unless Render names another language.
func NewRenderer(publicURL, defaultLang string) *Renderer {
	return NewRendererFrom(publicURL, func() string { return defaultLang })
}

// NewRendererFrom is NewRenderer with a default language read at every
// email, so a change applies without a restart.
func NewRendererFrom(publicURL string, defaultLang func() string) *Renderer {
	return &Renderer{publicURL: publicURL, defaultLang: defaultLang}
}

// layoutData is the root value of every template: email-specific values are
// under .Data, and the methods of Lang render text in the email's language.
type layoutData struct {
	Lang
	PublicURL string
	Data      any
}

// Lang returns the language of a tag, or the renderer's default language
// when the tag is empty or names no supported one.
func (r *Renderer) Lang(tag string) Lang {
	if _, ok := locale.Match(tag); !ok {
		tag = r.defaultLang()
	}
	return NewLang(tag)
}

// Render renders the named email in a language for the given recipients. An
// empty or unsupported language renders in the renderer's default one.
func (r *Renderer) Render(name, lang string, to []string, data any) (Message, error) {
	t, ok := emails[name]
	if !ok {
		return Message{}, fmt.Errorf("notify: unknown email template %q", name)
	}
	d := layoutData{Lang: r.Lang(lang), PublicURL: r.publicURL, Data: data}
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
