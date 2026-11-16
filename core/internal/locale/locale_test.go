package locale

import "testing"

func TestMatch(t *testing.T) {
	for tag, want := range map[string]string{"en": "en", "EN": "en", " en ": "en", "": "", "fr": "", "en-US": ""} {
		if got, ok := Match(tag); got != want || ok != (want != "") {
			t.Errorf("Match(%q) = %q, %v; want %q", tag, got, ok, want)
		}
	}
}
