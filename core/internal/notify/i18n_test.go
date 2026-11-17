package notify

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/rualens/rualens/core/internal/locale"
)

// withCatalogs replaces the catalogs and supported languages for a test.
func withCatalogs(t *testing.T, files map[string]string, supported ...string) {
	t.Helper()
	fsys := fstest.MapFS{}
	for name, data := range files {
		fsys["locales/"+name+".json"] = &fstest.MapFile{Data: []byte(data)}
	}
	parsed, err := loadCatalogs(fsys)
	if err != nil {
		t.Fatal(err)
	}
	savedCatalogs, savedSupported := catalogs, locale.Supported
	catalogs, locale.Supported = parsed, supported
	t.Cleanup(func() { catalogs, locale.Supported = savedCatalogs, savedSupported })
}

func TestLangLooksUpPerLanguage(t *testing.T) {
	withCatalogs(t, map[string]string{
		"en": `{"hello": "Hello {name}", "bye": "Bye", "items": {"one": "{count} item", "other": "{count} items"}}`,
		"it": `{"hello": "Ciao {name}", "items": {"one": "{count} elemento", "other": "{count} elementi"}}`,
	}, "en", "it")

	it := NewLang("it")
	for _, c := range []struct{ got, want string }{
		{it.T("hello", "name", "Ada"), "Ciao Ada"},
		{it.T("bye"), "Bye"},
		{it.T("missing"), "missing"},
		{it.T("items", "count", 1), "1 elemento"},
		{it.T("items", "count", 1200), "1.200 elementi"},
		{NewLang("en").T("items", "count", 1200), "1,200 items"},
		{NewLang("fr").T("hello", "name", "Ada"), "Hello Ada"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	if code := NewLang("fr").Code(); code != "en" {
		t.Errorf("unsupported language = %q, want en", code)
	}
}

func TestLoadCatalogsRequiresEnglish(t *testing.T) {
	fsys := fstest.MapFS{"locales/it.json": {Data: []byte(`{"a": "b"}`)}}
	if _, err := loadCatalogs(fsys); err == nil {
		t.Fatal("loadCatalogs succeeded without the English catalog")
	}
	fsys = fstest.MapFS{"locales/en.json": {Data: []byte(`{"a": 1}`)}}
	if _, err := loadCatalogs(fsys); err == nil {
		t.Fatal("loadCatalogs accepted a number as a message")
	}
}

func TestLangFormats(t *testing.T) {
	l := NewLang("en")
	at := time.Date(2026, 11, 2, 14, 5, 0, 0, time.UTC)
	for _, c := range []struct{ got, want string }{
		{l.Date(at), "Nov 2, 2026"},
		{l.DateTime(at), "Nov 2, 2026, 14:05 UTC"},
		{l.Day("2026-11-02"), "Nov 2, 2026"},
		{l.Day("soon"), "soon"},
		{l.Percent(97.25), "97.2%"},
		{l.Number(1234567), "1,234,567"},
		{l.List([]string{"a"}), "a"},
		{l.List([]string{"a", "b", "c"}), "a, b and c"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// TestTemplateKeys checks that every key the templates and code look up is
// in the English catalog, so no email shows a raw key.
func TestTemplateKeys(t *testing.T) {
	en := catalogs[locale.Default]
	has := func(key string) bool {
		if _, ok := en[key]; ok {
			return true
		}
		_, ok := en[key+".other"]
		return ok
	}
	files, err := fs.Glob(templateFS, "templates/*")
	if err != nil {
		t.Fatal(err)
	}
	keyPattern := regexp.MustCompile(`\$\.T "([\w.]+)"`)
	for _, f := range files {
		data, err := fs.ReadFile(templateFS, f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range keyPattern.FindAllStringSubmatch(string(data), -1) {
			if !has(m[1]) {
				t.Errorf("%s uses %q, missing from the English catalog", f, m[1])
			}
		}
	}
	for _, role := range []string{"viewer", "admin", "owner"} {
		if !has("invitation.role." + role) {
			t.Errorf("no name for role %s", role)
		}
	}
}

// TestRenderEveryTemplate renders each email in the default language and in
// an unsupported one, which falls back to it, and checks no key shows.
func TestRenderEveryTemplate(t *testing.T) {
	data := map[string]any{
		"Org": "Acme", "Channel": "Ops", "Inviter": "Alice", "Role": "admin", "Email": "bob@example.com", "Days": 7,
		"State": "open", "Summary": "Something happened", "URL": "https://dmarc.example.com/o/1", "OpenedAt": "x", "ResolvedAt": "y",
	}
	rawKey := regexp.MustCompile(`\b(test|channelTest|invitation|alert|digest|format)\.[a-z]\w*`)
	for name := range emails {
		for _, lang := range []string{"", "fr"} {
			var d any = data
			if name == "digest" {
				d = digestData{Org: "Acme", WeekStart: time.Now(), WeekEnd: time.Now(), URL: "https://dmarc.example.com/o/1"}
			}
			msg, err := NewRenderer("https://dmarc.example.com", "en").Render(name, lang, []string{"a@example.com"}, d)
			if err != nil {
				t.Errorf("%s in %q: %v", name, lang, err)
				continue
			}
			for _, part := range []string{msg.Subject, msg.Text, msg.HTML} {
				if k := rawKey.FindString(part); k != "" {
					t.Errorf("%s in %q shows key %q:\n%s", name, lang, k, part)
				}
			}
			if !strings.Contains(msg.HTML, `<html lang="en">`) {
				t.Errorf("%s in %q: HTML lang is not en", name, lang)
			}
		}
	}
}

// digestData has the fields the digest template reads, as digest.Data does.
type digestData struct {
	Org                    string
	WeekStart, WeekEnd     time.Time
	Messages               int64
	PassRate, PrevPassRate float64
	HasTrend               bool
	Trend                  int
	TrendPoints            float64
	TopFailing             []struct{}
	OpenAlerts, MoreAlerts int
	Alerts                 []struct{}
	URL                    string
}

// TestCatalogsComplete checks that every shipped catalog has every English
// message, so no email falls back to English.
func TestCatalogsComplete(t *testing.T) {
	base := func(key string) string {
		for _, form := range []string{".zero", ".one", ".two", ".few", ".many", ".other"} {
			if strings.HasSuffix(key, form) {
				return strings.TrimSuffix(key, form)
			}
		}
		return key
	}
	for code, catalog := range catalogs {
		has := map[string]bool{}
		for key := range catalog {
			has[base(key)] = true
		}
		for key := range catalogs[locale.Default] {
			if !has[base(key)] {
				t.Errorf("%s catalog misses %q", code, key)
			}
		}
		if _, ok := locale.Match(code); !ok {
			t.Errorf("%s catalog is not a supported language", code)
		}
	}
}

func TestItalianFormats(t *testing.T) {
	l := NewLang("it")
	at := time.Date(2026, 11, 2, 14, 5, 0, 0, time.UTC)
	for _, c := range []struct{ got, want string }{
		{l.DateTime(at), "2 nov 2026, 14:05 UTC"},
		{l.Percent(97.25), "97,2%"},
		{l.Number(1234567), "1.234.567"},
		{l.List([]string{"a", "b", "c"}), "a, b e c"},
		{l.T("digest.failingMessages", "count", 1), "1 messaggio"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
