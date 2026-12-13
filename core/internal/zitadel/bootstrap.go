// Package zitadel provisions the OIDC application RuaLens needs in a fresh
// Zitadel instance, and the external identity providers users sign in with.
package zitadel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	projectName = "RuaLens"
	appName     = "RuaLens Web"
)

// Options configures Bootstrap.
type Options struct {
	// Issuer is the public Zitadel URL.
	Issuer string
	// Client sends requests to Zitadel (see auth.HTTPClient).
	Client *http.Client
	// PATFile holds a personal access token of an IAM owner (machine user).
	PATFile string
	// PublicURL is the URL of the RuaLens web UI.
	PublicURL string
	// Wait is how long to wait for Zitadel and the PAT file to appear.
	Wait time.Duration
	// IdPs are the external identity providers to offer on the login page.
	IdPs []IdP
	// ManagedIdPs are the provider ids by kind returned by an earlier run.
	ManagedIdPs map[string]string
	// IdPOnly disables username and password login when IdPs are set.
	IdPOnly bool
	// KnownUsers are RuaLens users recorded under another issuer URL, as
	// subject to email; Result.ConfirmedUsers lists those of this instance.
	KnownUsers map[string]string
	// ActionsURL is the base URL Zitadel reaches the RuaLens API at, to
	// forward the groups of external identity providers. Empty skips it.
	ActionsURL string
	// ManagedActions are the action targets returned by an earlier run.
	ManagedActions *Actions
	// Branding is the branding version applied by an earlier run, from
	// Result.Branding; empty when none was.
	Branding string
	// Policies reports that an earlier run set the lockout and password
	// policies, from Result.Policies; they are then left to the console.
	Policies bool
}

// Result identifies the provisioned application, identity providers and
// action targets. When Bootstrap fails after creating some of them, the
// result still holds those created so far.
type Result struct {
	ProjectID string
	ClientID  string
	// IdPs are the ids of the configured identity providers by kind.
	IdPs map[string]string
	// ConfirmedUsers are the subjects of KnownUsers that are users of this
	// instance with the same email.
	ConfirmedUsers []string
	// Actions are the action targets, when ActionsURL is set.
	Actions *Actions
	// Branding is the version of the branding applied, to pass back in
	// Options.Branding.
	Branding string
	// Policies reports that the lockout and password policies are set, to
	// pass back in Options.Policies.
	Policies bool
}

// Bootstrap idempotently creates (or updates) the RuaLens project and its
// public OIDC application using PKCE and JWT access tokens.
func Bootstrap(ctx context.Context, o Options) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, o.Wait)
	defer cancel()

	c := &client{http: o.Client, base: strings.TrimRight(o.Issuer, "/")}
	pat, err := waitForPAT(ctx, o.PATFile, c.ready)
	if err != nil {
		return Result{}, err
	}
	c.token = pat
	if err := c.waitReady(ctx); err != nil {
		return Result{}, err
	}

	if err := c.ensureLoginURL(ctx); err != nil {
		return Result{}, err
	}
	projectID, err := c.ensureProject(ctx)
	if err != nil {
		return Result{}, err
	}
	clientID, err := c.ensureApp(ctx, projectID, o.PublicURL)
	if err != nil {
		return Result{}, err
	}
	confirmed, err := c.confirmUsers(ctx, o.KnownUsers)
	if err != nil {
		return Result{}, err
	}
	res := Result{ProjectID: projectID, ClientID: clientID, ConfirmedUsers: confirmed}
	if res.Branding, err = c.ensureBranding(ctx, o.Branding); err != nil {
		return res, err
	}
	if res.Policies, err = c.ensurePolicies(ctx, o.Policies); err != nil {
		return res, err
	}
	res.IdPs, err = c.ensureIdPs(ctx, o.IdPs, o.ManagedIdPs, o.IdPOnly)
	if err != nil || o.ActionsURL == "" {
		return res, err
	}
	res.Actions, err = c.ensureActions(ctx, o.ActionsURL, o.ManagedActions)
	return res, err
}

var (
	// patPoll is how often waitForPAT looks for the token file.
	patPoll = 3 * time.Second
	// patGrace is how long waitForPAT waits for the token file once
	// Zitadel is running.
	patGrace = 30 * time.Second
)

// waitForPAT waits for the access token Zitadel writes to path when it
// creates its instance. Zitadel writes it before it serves requests, so once
// ready reports Zitadel running, a file still missing after patGrace will not
// come: the instance was created earlier, as when its database was restored
// without the volume holding the file.
func waitForPAT(ctx context.Context, path string, ready func(context.Context) bool) (string, error) {
	var readySince time.Time
	for {
		b, err := os.ReadFile(path)
		if err == nil && len(bytes.TrimSpace(b)) > 0 {
			return string(bytes.TrimSpace(b)), nil
		}
		switch {
		case !ready(ctx):
			readySince = time.Time{}
		case readySince.IsZero():
			readySince = time.Now()
		case time.Since(readySince) >= patGrace:
			return "", fmt.Errorf("zitadel: no access token in %s although Zitadel is running. Zitadel writes it "+
				"only when it creates its instance: after restoring the zitadel database, restore the "+
				"zitadel-bootstrap volume from the same backup too", path)
		}
		slog.Info("waiting for Zitadel access token", "file", path)
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("zitadel: no access token in %s: %w", path, ctx.Err())
		case <-time.After(patPoll):
		}
	}
}

type client struct {
	http  *http.Client
	base  string
	token string
}

// checkReady reports whether Zitadel serves its OIDC discovery document.
func (c *client) checkReady(ctx context.Context) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/.well-known/openid-configuration", nil)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %s", resp.Status)
	}
	return nil
}

func (c *client) ready(ctx context.Context) bool { return c.checkReady(ctx) == nil }

func (c *client) waitReady(ctx context.Context) error {
	for {
		err := c.checkReady(ctx)
		if err == nil {
			return nil
		}
		slog.Info("waiting for Zitadel", "err", err)
		select {
		case <-ctx.Done():
			return fmt.Errorf("zitadel: not ready: %w", ctx.Err())
		case <-time.After(3 * time.Second):
		}
	}
}

func (c *client) do(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("zitadel: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return &apiError{Status: resp.StatusCode, Body: string(data), Path: path}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("zitadel: decode %s: %w", path, err)
		}
	}
	return nil
}

type apiError struct {
	Status int
	Body   string
	Path   string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("zitadel: %s: status %d: %s", e.Path, e.Status, e.Body)
}

func nameQuery(name string) map[string]any {
	return map[string]any{"queries": []any{map[string]any{
		"nameQuery": map[string]any{"name": name, "method": "TEXT_QUERY_METHOD_EQUALS"},
	}}}
}

func (c *client) ensureProject(ctx context.Context) (string, error) {
	var list struct {
		Result []struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	if err := c.do(ctx, http.MethodPost, "/management/v1/projects/_search", nameQuery(projectName), &list); err != nil {
		return "", err
	}
	if len(list.Result) > 0 {
		return list.Result[0].ID, nil
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, "/management/v1/projects", map[string]any{"name": projectName}, &created); err != nil {
		return "", err
	}
	slog.Info("created Zitadel project", "id", created.ID)
	return created.ID, nil
}

func (c *client) ensureApp(ctx context.Context, projectID, publicURL string) (string, error) {
	publicURL = strings.TrimRight(publicURL, "/")
	cfg := map[string]any{
		"redirectUris":             []string{publicURL + "/auth/callback"},
		"postLogoutRedirectUris":   []string{publicURL + "/"},
		"responseTypes":            []string{"OIDC_RESPONSE_TYPE_CODE"},
		"grantTypes":               []string{"OIDC_GRANT_TYPE_AUTHORIZATION_CODE", "OIDC_GRANT_TYPE_REFRESH_TOKEN"},
		"appType":                  "OIDC_APP_TYPE_USER_AGENT",
		"authMethodType":           "OIDC_AUTH_METHOD_TYPE_NONE",
		"accessTokenType":          "OIDC_TOKEN_TYPE_JWT",
		"idTokenUserinfoAssertion": true,
		// Development mode allows plain-http redirect URIs.
		"devMode": strings.HasPrefix(publicURL, "http://"),
	}

	var list struct {
		Result []struct {
			ID         string `json:"id"`
			OIDCConfig *struct {
				ClientID string `json:"clientId"`
			} `json:"oidcConfig"`
		} `json:"result"`
	}
	path := "/management/v1/projects/" + projectID + "/apps"
	if err := c.do(ctx, http.MethodPost, path+"/_search", nameQuery(appName), &list); err != nil {
		return "", err
	}
	for _, app := range list.Result {
		if app.OIDCConfig == nil {
			continue
		}
		err := c.do(ctx, http.MethodPut, path+"/"+app.ID+"/oidc_config", cfg, nil)
		if err != nil && !isNoChanges(err) {
			return "", err
		}
		return app.OIDCConfig.ClientID, nil
	}

	cfg["name"] = appName
	cfg["version"] = "OIDC_VERSION_1_0"
	var created struct {
		ClientID string `json:"clientId"`
	}
	if err := c.do(ctx, http.MethodPost, path+"/oidc", cfg, &created); err != nil {
		return "", err
	}
	slog.Info("created Zitadel OIDC application", "client_id", created.ClientID)
	return created.ClientID, nil
}
