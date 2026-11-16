package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/sources"
)

type nopConnector struct{}

func (nopConnector) Test(context.Context) error { return nil }
func (nopConnector) Fetch(_ context.Context, state json.RawMessage, _ sources.Handler) (json.RawMessage, error) {
	return state, nil
}

// accountConnector is a connector signed in as dmarc@tenant.example.
type accountConnector struct{ nopConnector }

func (accountConnector) Account(context.Context) (string, error) { return "dmarc@tenant.example", nil }

// oauthTestServer returns a server whose msgraph kind uses a fake token
// endpoint that issues refresh token "r-<code>".
func oauthTestServer(t *testing.T, pool *pgxpool.Pool) http.Handler {
	t.Helper()
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("code_verifier") == "" {
			http.Error(w, `{"error":"invalid_request"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "a", "refresh_token": "r-" + r.Form.Get("code"),
			"token_type": "Bearer", "expires_in": 3600})
	}))
	t.Cleanup(tokens.Close)
	return testServer(t, pool, &config.Config{PublicURL: "https://rualens.example"}, func(s *Server) {
		s.sources.SetOAuthProvider(sources.KindMSGraph, &sources.OAuthProvider{
			Client:   sources.OAuthClient{ClientID: "id", ClientSecret: "secret"},
			Endpoint: oauth2.Endpoint{AuthURL: "https://login.example/authorize", TokenURL: tokens.URL},
			Scopes:   func(json.RawMessage) []string { return []string{"Mail.Read"} },
			Validate: func(json.RawMessage) error { return nil },
			New:      func(json.RawMessage, *http.Client) (sources.Connector, error) { return accountConnector{}, nil },
		})
	})
}

// startFlow starts an authorization and returns its state and cookie.
func startFlow(t *testing.T, h http.Handler, orgID, user uuid.UUID, body string) (string, *http.Cookie) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/orgs/"+orgID.String()+"/sources/oauth/msgraph", strings.NewReader(body))
	req.Header.Set("X-Test-User", user.String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	u, err := url.Parse(out.AuthorizationURL)
	if err != nil || u.Host != "login.example" {
		t.Fatalf("authorization_url = %q", out.AuthorizationURL)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("cookies = %v", cookies)
	}
	return u.Query().Get("state"), cookies[0]
}

// callback calls the redirect endpoint and returns the redirect target.
func callback(t *testing.T, h http.Handler, query string, cookie *http.Cookie) *url.URL {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/oauth/callback?"+query, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("callback = %d %s", rec.Code, rec.Body)
	}
	u, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestOAuthFlow(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := oauthTestServer(t, pool)
	admin := users["admin"]
	sourcesPath := "/o/" + orgID.String() + "/sources"

	if code, _ := do(t, h, users["viewer"], http.MethodPost, "/api/v1/orgs/"+orgID.String()+"/sources/oauth/msgraph",
		`{"name":"M365"}`); code != http.StatusForbidden {
		t.Errorf("viewer start = %d, want 403", code)
	}
	if code, _ := do(t, h, admin, http.MethodPost, "/api/v1/orgs/"+orgID.String()+"/sources/oauth/imap",
		`{"name":"x"}`); code != http.StatusNotFound {
		t.Errorf("start imap = %d, want 404", code)
	}
	if code, _ := do(t, h, admin, http.MethodPost, "/api/v1/orgs/"+orgID.String()+"/sources",
		`{"name":"x","kind":"msgraph","config":{}}`); code != http.StatusBadRequest {
		t.Errorf("create msgraph without OAuth = %d, want 400", code)
	}

	state, cookie := startFlow(t, h, orgID, admin, `{"name":"M365","config":{"folder":"Inbox"},"poll_interval_seconds":600}`)
	loc := callback(t, h, "state="+state+"&code=c1", cookie)
	sourceID := loc.Query().Get("oauth_connected")
	if loc.Path != sourcesPath || sourceID == "" {
		t.Fatalf("redirect = %s", loc)
	}
	var (
		name     string
		interval int
		secret   []byte
	)
	if err := pool.QueryRow(ctx, `SELECT name, poll_interval_seconds, secret FROM sources WHERE id = $1 AND org_id = $2`,
		sourceID, orgID).Scan(&name, &interval, &secret); err != nil {
		t.Fatal(err)
	}
	if name != "M365" || interval != 600 || bytes.Contains(secret, []byte("r-c1")) {
		t.Errorf("source = %q %d, secret in plain text: %v", name, interval, bytes.Contains(secret, []byte("r-c1")))
	}

	// The list shows the signed-in account and counts the reports imported through the source.
	if _, err := pool.Exec(ctx, `INSERT INTO domains (org_id, name) VALUES ($1, 'oauth.example')`, orgID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO aggregate_reports (org_id, domain_id, source_id, reporter_org, report_id, date_begin, date_end, policy_domain,
			record_count, message_count, compliant_count)
		SELECT $1, d.id, $2, 'rep', 'r' || n, now(), now(), d.name, 0, 0, 0
		FROM domains d, generate_series(1, 2) n WHERE d.org_id = $1`, orgID, sourceID); err != nil {
		t.Fatal(err)
	}
	var list []struct {
		Account         string `json:"account"`
		ReportsImported int64  `json:"reports_imported"`
	}
	if code, body := doJSON(t, h, admin, http.MethodGet, "/api/v1/orgs/"+orgID.String()+"/sources", ``, &list); code != http.StatusOK || len(list) != 1 {
		t.Fatalf("list = %d %s", code, body)
	}
	if list[0].Account != "dmarc@tenant.example" || list[0].ReportsImported != 2 {
		t.Errorf("source = %+v, want the account and 2 reports", list[0])
	}

	// Each flow can be completed once.
	if loc := callback(t, h, "state="+state+"&code=c1", cookie); loc.Query().Get("oauth_error") == "" || loc.Path != "/" {
		t.Errorf("reused state redirect = %s", loc)
	}

	// The browser that completes the flow must be the one that started it.
	state, _ = startFlow(t, h, orgID, admin, `{"name":"Other"}`)
	if loc := callback(t, h, "state="+state+"&code=c2", &http.Cookie{Name: oauthCookie, Value: "forged"}); !strings.Contains(loc.Query().Get("oauth_error"), "another browser") {
		t.Errorf("forged cookie redirect = %s", loc)
	}

	// Expired flows are rejected.
	state, cookie = startFlow(t, h, orgID, admin, `{"name":"Late"}`)
	pool.Exec(ctx, `UPDATE oauth_flows SET expires_at = now() - interval '1 minute' WHERE state = $1`, state)
	if loc := callback(t, h, "state="+state+"&code=c3", cookie); !strings.Contains(loc.Query().Get("oauth_error"), "expired") {
		t.Errorf("expired redirect = %s", loc)
	}

	// Denied consent is reported.
	state, cookie = startFlow(t, h, orgID, admin, `{"name":"Denied"}`)
	if loc := callback(t, h, "state="+state+"&error=access_denied", cookie); !strings.Contains(loc.Query().Get("oauth_error"), "not granted") {
		t.Errorf("denied redirect = %s", loc)
	}

	// A user demoted after starting the flow cannot complete it.
	state, cookie = startFlow(t, h, orgID, admin, `{"name":"Demoted"}`)
	pool.Exec(ctx, `UPDATE memberships SET role = 'viewer' WHERE org_id = $1 AND user_id = $2`, orgID, admin)
	if loc := callback(t, h, "state="+state+"&code=c4", cookie); loc.Query().Get("oauth_error") == "" {
		t.Errorf("demoted redirect = %s", loc)
	}
	pool.Exec(ctx, `UPDATE memberships SET role = 'admin' WHERE org_id = $1 AND user_id = $2`, orgID, admin)

	var count int
	pool.QueryRow(ctx, `SELECT count(*) FROM sources WHERE org_id = $1`, orgID).Scan(&count)
	if count != 1 {
		t.Errorf("sources = %d, want 1", count)
	}

	// Reconnecting replaces the secret and clears the flag.
	pool.Exec(ctx, `UPDATE sources SET needs_reconnect = true WHERE id = $1`, sourceID)
	state, cookie = startFlow(t, h, orgID, admin, `{"source_id":"`+sourceID+`"}`)
	if loc := callback(t, h, "state="+state+"&code=c5", cookie); loc.Query().Get("oauth_connected") != sourceID {
		t.Fatalf("reconnect redirect = %s", loc)
	}
	var (
		reconnect bool
		resealed  []byte
	)
	pool.QueryRow(ctx, `SELECT needs_reconnect, secret FROM sources WHERE id = $1`, sourceID).Scan(&reconnect, &resealed)
	if reconnect || bytes.Equal(resealed, secret) {
		t.Errorf("after reconnect: needs_reconnect = %v, secret changed = %v", reconnect, !bytes.Equal(resealed, secret))
	}

	// Credentials of OAuth sources cannot be set directly.
	if code, _ := do(t, h, admin, http.MethodPatch, "/api/v1/orgs/"+orgID.String()+"/sources/"+sourceID,
		`{"secret":{"token":{}}}`); code != http.StatusBadRequest {
		t.Errorf("patch secret = %d, want 400", code)
	}
}
