package dnsprovider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestCatalog checks that the UI translates the label and help of every
// field: the English catalog repeats them, so a change here shows there,
// and the Italian one translates them.
func TestCatalog(t *testing.T) {
	type text struct {
		Label string `json:"label"`
		Help  string `json:"help"`
	}
	for _, lang := range []string{"en", "it"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "ui", "src", "locales", lang+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			DNSField map[string]map[string]text `json:"dnsField"`
		}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatalf("%s.json: %v", lang, err)
		}
		known := map[string]bool{}
		for _, k := range kinds {
			for _, f := range k.Fields {
				known[k.ID+"."+f.Key] = true
				tr, ok := c.DNSField[k.ID][f.Key]
				switch {
				case !ok || tr.Label == "":
					t.Errorf("%s.json: dnsField.%s.%s.label is missing", lang, k.ID, f.Key)
				case lang == "en" && tr.Label != f.Label:
					t.Errorf("en.json: dnsField.%s.%s.label = %q, want %q", k.ID, f.Key, tr.Label, f.Label)
				}
				switch {
				case (f.Help == "") != (tr.Help == ""):
					t.Errorf("%s.json: dnsField.%s.%s.help is set = %v, want %v", lang, k.ID, f.Key, tr.Help != "", f.Help != "")
				case lang == "en" && tr.Help != f.Help:
					t.Errorf("en.json: dnsField.%s.%s.help = %q, want %q", k.ID, f.Key, tr.Help, f.Help)
				}
			}
		}
		for kind, fields := range c.DNSField {
			for key := range fields {
				if !known[kind+"."+key] {
					t.Errorf("%s.json: dnsField.%s.%s is not a field of a provider", lang, kind, key)
				}
			}
		}
	}
}
