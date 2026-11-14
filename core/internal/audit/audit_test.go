package audit

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSanitize(t *testing.T) {
	var in any
	if err := json.Unmarshal([]byte(`{
		"name": "Hooks",
		"secret": {"signing_secret": "abc"},
		"config": {"url": "https://hooks.example.com/T000/B000/XXXX?key=1", "host": "imap.example.com"},
		"Password": "hunter2",
		"api_key": 1,
		"callback_url": "/relative/path",
		"items": [{"access_token": "t"}, "plain"]
	}`), &in); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name":         "Hooks",
		"secret":       Redacted,
		"config":       map[string]any{"url": "https://hooks.example.com", "host": "imap.example.com"},
		"Password":     Redacted,
		"api_key":      Redacted,
		"callback_url": Redacted,
		"items":        []any{map[string]any{"access_token": Redacted}, "plain"},
	}
	if got := Sanitize(in); !reflect.DeepEqual(got, want) {
		t.Errorf("Sanitize = %v\nwant %v", got, want)
	}
}
