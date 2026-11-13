package zitadel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
)

// Kinds of external identity providers.
const (
	IdPGoogle = "google"
	IdPEntra  = "entra"
	IdPOIDC   = "oidc"
)

// IdP is an external identity provider offered on the Zitadel login page.
type IdP struct {
	Kind         string
	Name         string
	ClientID     string
	ClientSecret string
	// TenantID restricts Entra ID to one tenant; empty allows any
	// organization.
	TenantID string
	// Issuer of a generic OIDC provider.
	Issuer string
	// Scopes of a generic OIDC provider.
	Scopes []string
}

// providerOptions creates users on their first external login and links
// existing users with the same email.
var providerOptions = map[string]any{
	"isLinkingAllowed":  true,
	"isCreationAllowed": true,
	"isAutoCreation":    true,
	"isAutoUpdate":      true,
	"autoLinking":       "AUTO_LINKING_OPTION_EMAIL",
}

// request returns the admin API path of the provider type and the body to
// create or update it.
func (p IdP) request() (string, map[string]any) {
	body := map[string]any{
		"name":            p.Name,
		"clientId":        p.ClientID,
		"clientSecret":    p.ClientSecret,
		"providerOptions": providerOptions,
	}
	switch p.Kind {
	case IdPGoogle:
		body["scopes"] = []string{"openid", "profile", "email"}
		return "/admin/v1/idps/google", body
	case IdPEntra:
		if p.TenantID != "" {
			body["tenant"] = map[string]any{"tenantId": p.TenantID}
		} else {
			body["tenant"] = map[string]any{"tenantType": "AZURE_AD_TENANT_TYPE_ORGANISATIONS"}
		}
		// Entra ID manages the addresses of its users.
		body["emailVerified"] = true
		return "/admin/v1/idps/azure", body
	default:
		body["issuer"] = p.Issuer
		body["scopes"] = p.Scopes
		// Read claims such as groups from the ID token as well.
		body["isIdTokenMapping"] = true
		return "/admin/v1/idps/generic_oidc", body
	}
}

// ensureIdPs creates or updates the configured identity providers and offers
// them on the login page. Providers in managed (ids by kind, from an earlier
// run) that are no longer configured are withdrawn from the login page but
// kept, so the accounts linked to them survive. It returns the ids of the
// configured providers by kind, including those created before an error, so
// the caller can record them and a retry does not create duplicates.
func (c *client) ensureIdPs(ctx context.Context, idps []IdP, managed map[string]string, idpOnly bool) (map[string]string, error) {
	ids := map[string]string{}
	for _, p := range idps {
		id, err := c.ensureIdP(ctx, p, managed[p.Kind])
		if err != nil {
			return ids, fmt.Errorf("zitadel: identity provider %s: %w", p.Name, err)
		}
		ids[p.Kind] = id
		err = c.do(ctx, http.MethodPost, "/admin/v1/policies/login/idps", map[string]any{"idpId": id}, nil)
		if err != nil && !isStatus(err, http.StatusConflict) {
			return ids, fmt.Errorf("zitadel: offer %s on the login page: %w", p.Name, err)
		}
	}
	for kind, id := range managed {
		if _, ok := ids[kind]; ok {
			continue
		}
		err := c.do(ctx, http.MethodDelete, "/admin/v1/policies/login/idps/"+id, nil, nil)
		if err != nil && !isStatus(err, http.StatusNotFound) {
			return ids, fmt.Errorf("zitadel: withdraw identity provider %s: %w", id, err)
		}
		slog.Info("withdrew Zitadel identity provider from the login page", "kind", kind, "id", id)
	}
	return ids, c.ensureLoginPolicy(ctx, len(idps) > 0, idpOnly && len(idps) > 0)
}

func (c *client) ensureIdP(ctx context.Context, p IdP, id string) (string, error) {
	path, body := p.request()
	if id != "" {
		err := c.do(ctx, http.MethodGet, "/admin/v1/idps/templates/"+id, nil, nil)
		switch {
		case isStatus(err, http.StatusNotFound):
			// Deleted in the console: create it again.
			id = ""
		case err != nil:
			return "", err
		}
	}
	if id != "" {
		err := c.do(ctx, http.MethodPut, path+"/"+id, body, nil)
		if err != nil && !isNoChanges(err) {
			return "", err
		}
		return id, nil
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, path, body, &created); err != nil {
		return "", err
	}
	slog.Info("created Zitadel identity provider", "kind", p.Kind, "name", p.Name, "id", created.ID)
	return created.ID, nil
}

// loginPolicyFields are the settable fields of the instance login policy.
var loginPolicyFields = []string{
	"allowUsernamePassword", "allowRegister", "allowExternalIdp", "forceMfa", "forceMfaLocalOnly",
	"passwordlessType", "hidePasswordReset", "ignoreUnknownUsernames", "defaultRedirectUri",
	"passwordCheckLifetime", "externalLoginCheckLifetime", "mfaInitSkipLifetime", "secondFactorCheckLifetime",
	"multiFactorCheckLifetime", "allowDomainDiscovery", "disableLoginWithEmail", "disableLoginWithPhone",
}

// ensureLoginPolicy allows external providers when there are any, and
// username and password login unless only external providers are wanted.
func (c *client) ensureLoginPolicy(ctx context.Context, external, idpOnly bool) error {
	var current struct {
		Policy map[string]any `json:"policy"`
	}
	if err := c.do(ctx, http.MethodGet, "/admin/v1/policies/login", nil, &current); err != nil {
		return fmt.Errorf("zitadel: read login policy: %w", err)
	}
	policy := map[string]any{}
	for k, v := range current.Policy {
		if slices.Contains(loginPolicyFields, k) {
			policy[k] = v
		}
	}
	if external {
		policy["allowExternalIdp"] = true
	}
	policy["allowUsernamePassword"] = !idpOnly
	err := c.do(ctx, http.MethodPut, "/admin/v1/policies/login", policy, nil)
	if err != nil && !isNoChanges(err) {
		return fmt.Errorf("zitadel: update login policy: %w", err)
	}
	return nil
}

func isStatus(err error, status int) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Status == status
}

// isNoChanges reports whether Zitadel rejected an update that changes
// nothing. The wording differs between resources.
func isNoChanges(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Status == http.StatusBadRequest &&
		(strings.Contains(ae.Body, "No changes") || strings.Contains(ae.Body, "has not been changed"))
}
