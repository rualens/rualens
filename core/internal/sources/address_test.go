package sources

import (
	"context"
	"encoding/json"
	"testing"
)

func TestConfigAddress(t *testing.T) {
	for _, tc := range []struct {
		kind, config, want string
	}{
		{KindIMAP, `{"username":"DMARC@corp.example"}`, "dmarc@corp.example"},
		{KindIMAP, `{"username":"dmarc"}`, ""},
		{KindIMAP, `{"username":"Dmarc <dmarc@corp.example>"}`, ""},
		{KindMSGraph, `{"mailbox":"shared@corp.example"}`, "shared@corp.example"},
		{KindMSGraph, `{}`, ""},
		{KindGmail, `{}`, ""},
	} {
		if got := ConfigAddress(tc.kind, json.RawMessage(tc.config)); got != tc.want {
			t.Errorf("ConfigAddress(%s, %s) = %q, want %q", tc.kind, tc.config, got, tc.want)
		}
	}
}

func TestConnectorAddress(t *testing.T) {
	ctx := context.Background()
	if a, err := newFakeGmail(t).connector(t, `{}`).Address(ctx); err != nil || a != "reports@gmail.example" {
		t.Errorf("Gmail address = %q, %v", a, err)
	}
	g := newFakeGraph(t)
	// Without a mail attribute, the user principal name.
	if a, err := g.connector(t, `{}`).Address(ctx); err != nil || a != "dmarc@tenant.example" {
		t.Errorf("Graph address = %q, %v", a, err)
	}
	if a, err := g.connector(t, `{"mailbox":"shared@example.com"}`).Address(ctx); err != nil || a != "shared@example.com" {
		t.Errorf("Graph shared mailbox address = %q, %v", a, err)
	}
}
