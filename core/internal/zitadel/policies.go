package zitadel

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

// The policies bootstrap-zitadel sets on a new instance.
const (
	// MaxPasswordAttempts locks a user after as many failed passwords, and
	// MaxOTPAttempts after as many failed one-time codes, until an
	// administrator unlocks the user or the password is reset.
	MaxPasswordAttempts = 10
	MaxOTPAttempts      = 10
	// MinPasswordLength is the shortest password accepted at sign-up and
	// password change.
	MinPasswordLength = 12
)

// count reads a uint64 that Zitadel's JSON sends as a string.
type count uint64

func (n *count) UnmarshalJSON(b []byte) error {
	v, err := strconv.ParseUint(strings.Trim(string(b), `"`), 10, 64)
	*n = count(v)
	return err
}

type lockoutPolicy struct {
	MaxPasswordAttempts count `json:"maxPasswordAttempts"`
	MaxOTPAttempts      count `json:"maxOtpAttempts"`
}

type complexityPolicy struct {
	MinLength    count `json:"minLength"`
	HasUppercase bool  `json:"hasUppercase"`
	HasLowercase bool  `json:"hasLowercase"`
	HasNumber    bool  `json:"hasNumber"`
	HasSymbol    bool  `json:"hasSymbol"`
}

// zitadelComplexity is the password complexity Zitadel starts with.
var zitadelComplexity = complexityPolicy{MinLength: 8, HasUppercase: true, HasLowercase: true, HasNumber: true, HasSymbol: true}

// ensurePolicies sets the lockout and password complexity policies of the
// instance, unless they were set before (applied) or an administrator
// changed them from Zitadel's defaults. It returns whether they are set, to
// pass back as applied, so later runs leave them to the console.
func (c *client) ensurePolicies(ctx context.Context, applied bool) (bool, error) {
	if applied {
		return true, nil
	}
	var lockout struct {
		Policy lockoutPolicy `json:"policy"`
	}
	if err := c.do(ctx, http.MethodGet, "/admin/v1/policies/lockout", nil, &lockout); err != nil {
		return false, fmt.Errorf("zitadel: read the lockout policy: %w", err)
	}
	if lockout.Policy == (lockoutPolicy{}) {
		body := map[string]any{"maxPasswordAttempts": MaxPasswordAttempts, "maxOtpAttempts": MaxOTPAttempts}
		if err := c.do(ctx, http.MethodPut, "/admin/v1/policies/password/lockout", body, nil); err != nil && !isNoChanges(err) {
			return false, fmt.Errorf("zitadel: set the lockout policy: %w", err)
		}
		slog.Info("set the lockout policy of Zitadel", "max_password_attempts", MaxPasswordAttempts, "max_otp_attempts", MaxOTPAttempts)
	}
	var complexity struct {
		Policy complexityPolicy `json:"policy"`
	}
	if err := c.do(ctx, http.MethodGet, "/admin/v1/policies/password/complexity", nil, &complexity); err != nil {
		return false, fmt.Errorf("zitadel: read the password complexity policy: %w", err)
	}
	if complexity.Policy == zitadelComplexity {
		p := zitadelComplexity
		body := map[string]any{"minLength": MinPasswordLength, "hasUppercase": p.HasUppercase, "hasLowercase": p.HasLowercase,
			"hasNumber": p.HasNumber, "hasSymbol": p.HasSymbol}
		if err := c.do(ctx, http.MethodPut, "/admin/v1/policies/password/complexity", body, nil); err != nil && !isNoChanges(err) {
			return false, fmt.Errorf("zitadel: set the password complexity policy: %w", err)
		}
		slog.Info("set the password complexity policy of Zitadel", "min_length", MinPasswordLength)
	}
	return true, nil
}
