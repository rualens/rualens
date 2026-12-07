package zitadel

import (
	"context"
	"testing"
)

func TestEnsureBranding(t *testing.T) {
	f, c := newFakeAdmin(t)
	ctx := context.Background()
	v, err := c.ensureBranding(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if v != BrandingVersion() || f.activations != 1 || f.label["disableWatermark"] != true || f.label["primaryColor"] != "#111110" {
		t.Errorf("branding %q: %d activations, policy %v", v, f.activations, f.label)
	}
	for _, a := range brandingAssets {
		if f.assets[a] != "image/png" {
			t.Errorf("asset %s = %q, want a PNG", a, f.assets[a])
		}
	}
	// The same branding is not applied again.
	if _, err := c.ensureBranding(ctx, v); err != nil || f.activations != 1 {
		t.Errorf("second run: %v, %d activations", err, f.activations)
	}
}
