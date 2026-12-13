package zitadel

import (
	"context"
	"testing"
)

func TestEnsurePolicies(t *testing.T) {
	ctx := context.Background()

	// A new instance gets the RuaLens policies.
	f, c := newFakeAdmin(t)
	applied, err := c.ensurePolicies(ctx, false)
	if err != nil || !applied {
		t.Fatalf("ensurePolicies = %v, %v", applied, err)
	}
	if f.lockout["maxPasswordAttempts"] != float64(MaxPasswordAttempts) || f.lockout["maxOtpAttempts"] != float64(MaxOTPAttempts) {
		t.Errorf("lockout = %v", f.lockout)
	}
	if f.complexity["minLength"] != float64(MinPasswordLength) || f.complexity["hasSymbol"] != true {
		t.Errorf("complexity = %v", f.complexity)
	}

	// Once applied, they are left to the console, even when set back.
	f.lockout = map[string]any{}
	if applied, err := c.ensurePolicies(ctx, true); err != nil || !applied || len(f.lockout) != 0 {
		t.Errorf("second run: %v, %v, lockout %v", applied, err, f.lockout)
	}

	// Policies an administrator changed before are kept.
	f, c = newFakeAdmin(t)
	f.lockout = map[string]any{"maxPasswordAttempts": "3"}
	f.complexity = map[string]any{"minLength": "16", "hasUppercase": true}
	if _, err := c.ensurePolicies(ctx, false); err != nil {
		t.Fatal(err)
	}
	if len(f.policyPuts) != 0 {
		t.Errorf("changed policies were updated: %v", f.policyPuts)
	}
}
