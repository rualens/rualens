package notify

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/rualens/rualens/core/internal/locale"
)

// Email text comes from per-language catalogs in locales/<lang>.json, nested
// objects of messages flattened to dotted keys. A message names its values
// in braces, e.g. "Hello {name}". A message that depends on a number is an
// object of CLDR plural forms ("one", "other", …) chosen by the "count"
// value. A language without a key falls back to English, and English to the
// key itself.
//
//go:embed locales
var localeFS embed.FS

var catalogs = mustLoadCatalogs()

func mustLoadCatalogs() map[string]map[string]string {
	c, err := loadCatalogs(localeFS)
	if err != nil {
		panic(err)
	}
	return c
}

func loadCatalogs(fsys fs.FS) (map[string]map[string]string, error) {
	files, err := fs.Glob(fsys, "locales/*.json")
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	for _, f := range files {
		raw, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		var tree map[string]any
		if err := json.Unmarshal(raw, &tree); err != nil {
			return nil, fmt.Errorf("notify: parse %s: %w", f, err)
		}
		flat := map[string]string{}
		if err := flatten("", tree, flat); err != nil {
			return nil, fmt.Errorf("notify: %s: %w", f, err)
		}
		out[strings.TrimSuffix(path.Base(f), ".json")] = flat
	}
	if _, ok := out[locale.Default]; !ok {
		return nil, fmt.Errorf("notify: no %s catalog", locale.Default)
	}
	return out, nil
}

func flatten(prefix string, tree map[string]any, out map[string]string) error {
	for k, v := range tree {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch v := v.(type) {
		case string:
			out[key] = v
		case map[string]any:
			if err := flatten(key, v, out); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s is neither a message nor an object", key)
		}
	}
	return nil
}

// Lang renders text and values in one language.
type Lang struct {
	code    string
	tag     language.Tag
	printer *message.Printer
}

// NewLang returns the language of a tag, or the default language when the
// tag names no supported one.
func NewLang(tag string) Lang {
	code, ok := locale.Match(tag)
	if !ok {
		code = locale.Default
	}
	t := language.Make(code)
	return Lang{code: code, tag: t, printer: message.NewPrinter(t)}
}

// Code is the language's BCP 47 tag.
func (l Lang) Code() string { return l.code }

func (l Lang) lookup(key string) (string, bool) {
	if m, ok := catalogs[l.code][key]; ok {
		return m, true
	}
	m, ok := catalogs[locale.Default][key]
	return m, ok
}

var placeholder = regexp.MustCompile(`\{(\w+)\}`)

// T returns the message of key with its values filled in. args alternate
// value names and values; numbers and times are formatted for the language.
func (l Lang) T(key string, args ...any) string {
	values := map[string]any{}
	for i := 0; i+1 < len(args); i += 2 {
		if name, ok := args[i].(string); ok {
			values[name] = args[i+1]
		}
	}
	msg, ok := l.lookup(key)
	if count, isCount := values["count"]; isCount {
		if form, found := l.lookup(key + "." + l.pluralForm(count)); found {
			msg, ok = form, true
		} else if form, found := l.lookup(key + ".other"); found {
			msg, ok = form, true
		}
	}
	if !ok {
		return key
	}
	return placeholder.ReplaceAllStringFunc(msg, func(m string) string {
		v, ok := values[m[1:len(m)-1]]
		if !ok {
			return m
		}
		return l.Value(v)
	})
}

// pluralForm returns the CLDR plural category of an integer count.
func (l Lang) pluralForm(count any) string {
	n, err := strconv.ParseInt(fmt.Sprint(count), 10, 64)
	if err != nil {
		return "other"
	}
	if n < 0 {
		n = -n
	}
	digits := []byte(strconv.FormatInt(n, 10))
	for i := range digits {
		digits[i] -= '0'
	}
	switch plural.Cardinal.MatchDigits(l.tag, digits, len(digits), 0) {
	case plural.Zero:
		return "zero"
	case plural.One:
		return "one"
	case plural.Two:
		return "two"
	case plural.Few:
		return "few"
	case plural.Many:
		return "many"
	}
	return "other"
}

// Value formats a value for the language: integers with grouping, floats
// with one decimal, times as dates and times in UTC.
func (l Lang) Value(v any) string {
	switch v := v.(type) {
	case int, int32, int64:
		return l.printer.Sprintf("%d", v)
	case float64:
		return l.printer.Sprintf("%.1f", v)
	case time.Time:
		return l.DateTime(v)
	case *time.Time:
		if v == nil {
			return ""
		}
		return l.DateTime(*v)
	}
	return fmt.Sprint(v)
}

// Number formats an integer with the language's grouping.
func (l Lang) Number(n int64) string { return l.printer.Sprintf("%d", n) }

// Percent formats a percentage with one decimal, e.g. 97.5%.
func (l Lang) Percent(p float64) string { return l.T("format.percent", "value", p) }

// Date formats the UTC day of a time, e.g. Nov 17, 2026.
func (l Lang) Date(t time.Time) string {
	t = t.UTC()
	return l.T("format.date", "day", strconv.Itoa(t.Day()), "month", l.T(fmt.Sprintf("format.month.%d", t.Month())),
		"year", strconv.Itoa(t.Year()))
}

// Day formats a day given as YYYY-MM-DD, or returns it as it is when it is
// not one.
func (l Lang) Day(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return l.Date(t)
}

// DateTime formats a time in UTC, e.g. Nov 17, 2026, 14:05 UTC.
func (l Lang) DateTime(t time.Time) string {
	return l.T("format.dateTime", "date", l.Date(t), "time", t.UTC().Format("15:04"))
}

// List joins items as a sentence does, e.g. "a, b and c".
func (l Lang) List(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return l.T("format.list", "items", strings.Join(items[:len(items)-1], l.T("format.listSeparator")), "last", items[len(items)-1])
}
