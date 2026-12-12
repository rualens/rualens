package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/rualens/rualens/core/internal/config"
)

// TestAuditCoverage checks that every route changing an organization has an
// audit action, and that every audit action has a route.
func TestAuditCoverage(t *testing.T) {
	s := New(&config.Config{}, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h := s.routes(func(next http.Handler) http.Handler { return next })
	routes, ok := h.(chi.Routes)
	if !ok {
		t.Fatalf("routes() is a %T, not chi.Routes", h)
	}
	seen := map[string]bool{}
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !isMutation(method) || !strings.HasPrefix(route, "/api/v1/orgs/{orgID}") {
			return nil
		}
		key := method + " " + route
		seen[key] = true
		if _, ok := auditActions[key]; !ok {
			t.Errorf("%s has no audit action", key)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range auditActions {
		if !seen[key] {
			t.Errorf("audit action for %s, which is not a route", key)
		}
	}
}

// TestAuditActionLabels checks that the interface lists every audit action
// of the routes in its action filter and names it in every language.
func TestAuditActionLabels(t *testing.T) {
	ui := filepath.Join("..", "..", "..", "ui", "src")
	src, err := os.ReadFile(filepath.Join(ui, "lib", "audit.ts"))
	if err != nil {
		t.Skipf("no interface sources: %v", err)
	}
	locales, err := filepath.Glob(filepath.Join(ui, "locales", "*.json"))
	if err != nil || len(locales) == 0 {
		t.Fatalf("no catalogs in %s: %v", ui, err)
	}
	catalogs := map[string]map[string]any{}
	for _, f := range locales {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			Audit map[string]any `json:"audit"`
		}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		catalogs[filepath.Base(f)] = c.Audit
	}
	has := func(m map[string]any, path ...string) bool {
		for i, k := range path {
			v, ok := m[k]
			if !ok {
				return false
			}
			if i == len(path)-1 {
				s, ok := v.(string)
				return ok && s != ""
			}
			if m, ok = v.(map[string]any); !ok {
				return false
			}
		}
		return false
	}
	for _, action := range auditActions {
		if !strings.Contains(string(src), "'"+action+"'") {
			t.Errorf("%s is not in the action filter of ui/src/lib/audit.ts", action)
		}
		typ, verb, _ := strings.Cut(action, ".")
		for name, c := range catalogs {
			if !has(c, "action", typ, verb) || !has(c, "group", typ) || !has(c, "allOf", typ) {
				t.Errorf("%s has no audit.action, audit.group or audit.allOf label in %s", action, name)
			}
		}
	}
}

type auditPage struct {
	Items []struct {
		ActorUserID  *string        `json:"actor_user_id"`
		ActorTokenID *string        `json:"actor_token_id"`
		ActorName    string         `json:"actor_name"`
		Action       string         `json:"action"`
		TargetType   string         `json:"target_type"`
		TargetID     string         `json:"target_id"`
		Details      map[string]any `json:"details"`
	} `json:"items"`
	NextCursor string `json:"next_cursor"`
}

func TestAuditLog(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	otherOrg, otherUsers := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String()
	admin := users["admin"]

	list := func(query string) auditPage {
		t.Helper()
		var page auditPage
		if code, body := doJSON(t, h, admin, http.MethodGet, base+"/audit-log"+query, ``, &page); code != http.StatusOK {
			t.Fatalf("audit log %s: %d %s", query, code, body)
		}
		return page
	}

	code, domain := do(t, h, admin, http.MethodPost, base+"/domains", `{"name": "audit.example"}`)
	if code != http.StatusCreated {
		t.Fatalf("create domain: %d %v", code, domain)
	}
	// Failed and read-only requests record nothing.
	if code, _ := do(t, h, admin, http.MethodPost, base+"/domains", `{"name": ""}`); code != http.StatusBadRequest {
		t.Fatalf("invalid domain: %d", code)
	}
	if code, _ := do(t, h, users["viewer"], http.MethodPost, base+"/domains", `{"name": "viewer.example"}`); code != http.StatusForbidden {
		t.Fatalf("viewer domain: %d", code)
	}
	do(t, h, admin, http.MethodGet, base+"/domains", ``)

	page := list("")
	if len(page.Items) != 1 {
		t.Fatalf("events = %+v, want 1", page.Items)
	}
	e := page.Items[0]
	if e.Action != "domain.create" || e.TargetType != "domain" || e.TargetID != domain["id"] ||
		e.ActorUserID == nil || *e.ActorUserID != admin.String() || e.ActorTokenID != nil {
		t.Errorf("event = %+v", e)
	}
	if req, _ := e.Details["request"].(map[string]any); req["name"] != "audit.example" {
		t.Errorf("details = %v", e.Details)
	}

	// Secrets never reach the log.
	const webhookSecret, imapPassword = "whsec-0123456789abcdef", "imap-hunter2"
	if code, out := do(t, h, admin, http.MethodPost, base+"/notification-channels",
		`{"name":"Hooks","kind":"webhook","config":{"url":"https://hooks.example.com/T000/sekrit-path"},"secret":{"signing_secret":"`+webhookSecret+`"}}`); code != http.StatusCreated {
		t.Fatalf("create channel: %d %v", code, out)
	}
	if code, out := do(t, h, admin, http.MethodPost, base+"/sources",
		`{"name":"Mailbox","kind":"imap","config":{"host":"imap.example.com","port":993,"username":"dmarc"},"secret":{"password":"`+imapPassword+`"}}`); code != http.StatusCreated {
		t.Fatalf("create source: %d %v", code, out)
	}
	var token struct {
		Token string `json:"token"`
	}
	if code, body := doJSON(t, h, admin, http.MethodPost, base+"/api-tokens", `{"name": "ci", "role": "admin"}`, &token); code != http.StatusCreated {
		t.Fatalf("create token: %d %s", code, body)
	}
	var raw string
	if err := pool.QueryRow(context.Background(), `SELECT coalesce(string_agg(details::text, ' '), '') FROM audit_events WHERE org_id = $1`,
		orgID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{webhookSecret, "sekrit-path", imapPassword, token.Token} {
		if strings.Contains(raw, secret) {
			t.Errorf("audit details contain %q: %s", secret, raw)
		}
	}
	if !strings.Contains(raw, "https://hooks.example.com") {
		t.Errorf("webhook host missing from details: %s", raw)
	}

	// Changes made with an API token name the token.
	if code, out := doToken(t, h, token.Token, http.MethodPost, base+"/domains", `{"name": "token.example"}`); code != http.StatusCreated {
		t.Fatalf("token domain: %d %v", code, out)
	}
	page = list("?action=domain.create")
	if len(page.Items) != 2 || page.Items[0].ActorTokenID == nil || page.Items[0].ActorUserID != nil || page.Items[0].ActorName != "ci" {
		t.Errorf("token event = %+v", page.Items)
	}

	// Filters and paging.
	if page := list("?action=channel."); len(page.Items) != 1 || page.Items[0].Action != "channel.create" {
		t.Errorf("action prefix = %+v", page.Items)
	}
	if page := list("?actor=" + users["owner"].String()); len(page.Items) != 0 {
		t.Errorf("owner events = %+v", page.Items)
	}
	if page := list("?from=2000-01-01&to=2000-01-02"); len(page.Items) != 0 {
		t.Errorf("events in 2000 = %+v", page.Items)
	}
	all := list("")
	var paged []string
	cursor := ""
	for range 10 {
		page := list("?limit=2" + cursor)
		for _, e := range page.Items {
			paged = append(paged, e.Action+e.TargetID)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = "&cursor=" + url.QueryEscape(page.NextCursor)
	}
	if len(all.Items) != 5 || len(paged) != len(all.Items) {
		t.Errorf("paged %d events, all %d", len(paged), len(all.Items))
	}
	for _, q := range []string{"?limit=0", "?limit=201", "?actor=x", "?from=yesterday", "?cursor=x"} {
		if code, _ := do(t, h, admin, http.MethodGet, base+"/audit-log"+q, ``); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", q, code)
		}
	}

	// Viewers cannot read the log, and organizations see only their events.
	if code, _ := do(t, h, users["viewer"], http.MethodGet, base+"/audit-log", ``); code != http.StatusForbidden {
		t.Errorf("viewer: %d, want 403", code)
	}
	var other auditPage
	if code, body := doJSON(t, h, otherUsers["admin"], http.MethodGet, "/api/v1/orgs/"+otherOrg.String()+"/audit-log", ``, &other); code != http.StatusOK || len(other.Items) != 0 {
		t.Errorf("other org: %d %s", code, body)
	}

	// Deleting the organization deletes its log.
	if code, _ := do(t, h, users["owner"], http.MethodDelete, base, ``); code != http.StatusNoContent {
		t.Fatalf("delete org: %d", code)
	}
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE org_id = $1`, orgID).Scan(&n); err != nil || n != 0 {
		t.Errorf("events after delete = %d, %v", n, err)
	}
}
