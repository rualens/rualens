package zitadel

import (
	"context"
	"testing"
)

// TestEnsureLoginURL checks that a stack whose public URL changed sends
// sign-in to the login app on the new URL, and that a second run changes
// nothing.
func TestEnsureLoginURL(t *testing.T) {
	f, c := newFakeAdmin(t)
	f.loginV2 = map[string]any{"required": true, "baseUri": "http://auth.localhost:8080/ui/v2/login/", "source": "SOURCE_INSTANCE"}
	ctx := context.Background()
	if err := c.ensureLoginURL(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.loginV2["baseUri"]; got != c.base+"/ui/v2/login/" || f.loginV2["required"] != true {
		t.Errorf("loginV2 = %v, want the login app on %s", f.loginV2, c.base)
	}
	if err := c.ensureLoginURL(ctx); err != nil || f.featurePuts != 1 {
		t.Errorf("second run: %v, %d updates, want 1", err, f.featurePuts)
	}
}
