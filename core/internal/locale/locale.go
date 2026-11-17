// Package locale lists the languages RuaLens ships, for the UI and emails.
package locale

import "strings"

// Default is the language used when no preference is known.
const Default = "en"

// Supported are the shipped languages, as BCP 47 tags. Adding a language to
// the UI adds it here.
var Supported = []string{"en", "it"}

// Match returns the supported language a tag names, ignoring case, and
// whether there is one.
func Match(tag string) (string, bool) {
	for _, s := range Supported {
		if strings.EqualFold(s, strings.TrimSpace(tag)) {
			return s, true
		}
	}
	return "", false
}
