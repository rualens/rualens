package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/alerts"
	"github.com/rualens/rualens/core/internal/config"
)

// stubEvaluator is an alert type that never fires and accepts params with a
// positive "min".
type stubEvaluator struct{}

func (stubEvaluator) Type() string                   { return "stub" }
func (stubEvaluator) DefaultParams() json.RawMessage { return json.RawMessage(`{"min":10}`) }
func (stubEvaluator) ValidateParams(p json.RawMessage) (json.RawMessage, error) {
	var v struct {
		Min int `json:"min"`
	}
	if err := json.Unmarshal(p, &v); err != nil || v.Min < 1 {
		return nil, errors.New("min must be positive")
	}
	return json.Marshal(v)
}

func (stubEvaluator) Evaluate(context.Context, *pgxpool.Pool, uuid.UUID, json.RawMessage) ([]alerts.Firing, error) {
	return nil, nil
}

func withAlerts(s *Server) { s.alerts = alerts.NewRegistry(stubEvaluator{}) }

func TestAlertRules(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{}, withAlerts)
	org := "/api/v1/orgs/" + orgID.String()
	admin, viewer := users["admin"], users["viewer"]

	rule := func() map[string]any {
		t.Helper()
		var rules []map[string]any
		code, _ := doJSON(t, h, viewer, http.MethodGet, org+"/alert-rules", ``, &rules)
		if code != http.StatusOK || len(rules) != 1 || rules[0]["type"] != "stub" {
			t.Fatalf("rules: %d %v", code, rules)
		}
		return rules[0]
	}

	// Default rules are disabled until the first channel is created, which
	// they then notify.
	if r := rule(); r["enabled"] != false || r["params"].(map[string]any)["min"] != 10.0 {
		t.Errorf("default rule = %v", r)
	}
	code, ch := do(t, h, admin, http.MethodPost, org+"/notification-channels",
		`{"name":"Hook","kind":"webhook","config":{"url":"https://hooks.example.com"}}`)
	if code != http.StatusCreated {
		t.Fatalf("create channel: %d %v", code, ch)
	}
	if r := rule(); r["enabled"] != true || len(r["channel_ids"].([]any)) != 1 || r["channel_ids"].([]any)[0] != ch["id"] {
		t.Errorf("rule after first channel = %v", r)
	}

	// Edited rules are left alone when channels come and go.
	code, body := do(t, h, admin, http.MethodPatch, org+"/alert-rules/stub", `{"enabled":false,"params":{"min":5}}`)
	if code != http.StatusOK || body["enabled"] != false || body["params"].(map[string]any)["min"] != 5.0 {
		t.Fatalf("update: %d %v", code, body)
	}
	if code, _ := do(t, h, admin, http.MethodDelete, org+"/notification-channels/"+ch["id"].(string), ``); code != http.StatusNoContent {
		t.Fatalf("delete channel: %d", code)
	}
	_, ch = do(t, h, admin, http.MethodPost, org+"/notification-channels",
		`{"name":"Hook 2","kind":"webhook","config":{"url":"https://hooks.example.com"}}`)
	if r := rule(); r["enabled"] != false || len(r["channel_ids"].([]any)) != 0 {
		t.Errorf("edited rule changed: %v", r)
	}

	code, body = do(t, h, admin, http.MethodPatch, org+"/alert-rules/stub",
		`{"enabled":true,"channel_ids":["`+ch["id"].(string)+`","`+ch["id"].(string)+`"]}`)
	if code != http.StatusOK || body["enabled"] != true || len(body["channel_ids"].([]any)) != 1 {
		t.Errorf("set channels: %d %v", code, body)
	}

	otherOrg, otherUsers := testOrg(t, pool)
	_, foreign := do(t, h, otherUsers["admin"], http.MethodPost, "/api/v1/orgs/"+otherOrg.String()+"/notification-channels",
		`{"name":"Theirs","kind":"webhook","config":{"url":"https://hooks.example.com"}}`)
	for _, tt := range []struct {
		user uuid.UUID
		path string
		body string
		want int
	}{
		{viewer, "stub", `{"enabled":true}`, http.StatusForbidden},
		{admin, "nope", `{"enabled":true}`, http.StatusNotFound},
		{admin, "stub", `{"params":{"min":0}}`, http.StatusBadRequest},
		{admin, "stub", `{"channel_ids":["` + foreign["id"].(string) + `"]}`, http.StatusBadRequest},
		{admin, "stub", `{"channel_ids":["` + uuid.NewString() + `"]}`, http.StatusBadRequest},
	} {
		if code, body := do(t, h, tt.user, http.MethodPatch, org+"/alert-rules/"+tt.path, tt.body); code != tt.want {
			t.Errorf("PATCH %s %s: %d %v, want %d", tt.path, tt.body, code, body, tt.want)
		}
	}
	if r := rule(); len(r["channel_ids"].([]any)) != 1 || r["params"].(map[string]any)["min"] != 5.0 {
		t.Errorf("rejected updates changed the rule: %v", r)
	}
}

func TestListAlerts(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{}, withAlerts)
	base := "/api/v1/orgs/" + orgID.String() + "/alerts"

	if _, err := pool.Exec(context.Background(), `
		INSERT INTO alerts (org_id, type, subject, summary, state, opened_at, resolved_at) VALUES
			($1, 'stub', 'a', 'A', 'resolved', now() - interval '3 days', now() - interval '2 days'),
			($1, 'stub', 'b', 'B on example.com', 'open', now() - interval '2 days', NULL),
			($1, 'other', 'c', 'C', 'open', now() - interval '1 day', NULL),
			($1, 'stub', 'd', 'D', 'resolved', now() - interval '1 hour', now())`, orgID); err != nil {
		t.Fatal(err)
	}
	subjects := func(query string, wantTotal int) []string {
		t.Helper()
		var p struct {
			Items []alerts.Alert `json:"items"`
			Total int            `json:"total"`
		}
		if code, _ := doJSON(t, h, users["viewer"], http.MethodGet, base+query, ``, &p); code != http.StatusOK {
			t.Fatalf("GET %s: %d", query, code)
		}
		if p.Total != wantTotal {
			t.Errorf("%s: total = %d, want %d", query, p.Total, wantTotal)
		}
		var out []string
		for _, a := range p.Items {
			out = append(out, a.Subject)
		}
		return out
	}
	eq := func(got []string, want ...string) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}

	// Open alerts first, newest first within each state.
	if got := subjects("", 4); !eq(got, "c", "b", "d", "a") {
		t.Errorf("all = %v", got)
	}
	if got := subjects("?state=resolved", 2); !eq(got, "d", "a") {
		t.Errorf("resolved = %v", got)
	}
	if got := subjects("?type=stub&state=open", 1); !eq(got, "b") {
		t.Errorf("open stub = %v", got)
	}
	if got := subjects("?limit=2&offset=1", 4); !eq(got, "b", "d") {
		t.Errorf("page = %v", got)
	}
	if got := subjects("?q=Example.COM", 1); !eq(got, "b") {
		t.Errorf("search = %v", got)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE alerts SET details = '{"ip": "192.0.2.7"}' WHERE org_id = $1 AND subject = 'd'`,
		orgID); err != nil {
		t.Fatal(err)
	}
	if got := subjects("?q=192.0.2&state=resolved", 1); !eq(got, "d") {
		t.Errorf("search details = %v", got)
	}
	for _, q := range []string{"?state=closed", "?limit=0", "?offset=-1"} {
		if code, _ := do(t, h, users["viewer"], http.MethodGet, base+q, ``); code != http.StatusBadRequest {
			t.Errorf("GET %s: %d, want 400", q, code)
		}
	}
	// One alert, with the notifications sent for it.
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `
		UPDATE alerts SET notifications = '[{"state":"open","at":"2026-11-01T10:00:00Z","channels":["Ops"]}]'
		WHERE org_id = $1 AND subject = 'b' RETURNING id`, orgID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	var a struct {
		alerts.Alert
		Notifications []alerts.Notification `json:"notifications"`
	}
	if code, _ := doJSON(t, h, users["viewer"], http.MethodGet, base+"/"+id.String(), ``, &a); code != http.StatusOK {
		t.Fatalf("GET alert: %d", code)
	}
	if a.Subject != "b" || a.State != alerts.StateOpen || len(a.Notifications) != 1 || a.Notifications[0].Channels[0] != "Ops" {
		t.Errorf("alert = %+v", a)
	}
	// The list carries them too, and an empty list for alerts never notified.
	var p struct {
		Items []struct {
			Subject       string                `json:"subject"`
			Notifications []alerts.Notification `json:"notifications"`
		} `json:"items"`
	}
	doJSON(t, h, users["viewer"], http.MethodGet, base, ``, &p)
	for _, x := range p.Items {
		if want := map[bool]int{true: 1, false: 0}[x.Subject == "b"]; x.Notifications == nil || len(x.Notifications) != want {
			t.Errorf("%s: notifications = %v", x.Subject, x.Notifications)
		}
	}
	// Unknown, malformed and other organizations' alerts are not found.
	otherOrg, _ := testOrg(t, pool)
	var other uuid.UUID
	if err := pool.QueryRow(context.Background(), `
		INSERT INTO alerts (org_id, type, subject, summary) VALUES ($1, 'stub', 'x', 'X') RETURNING id`, otherOrg).Scan(&other); err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{uuid.NewString(), "nope", other.String()} {
		if code, _ := do(t, h, users["viewer"], http.MethodGet, base+"/"+x, ``); code != http.StatusNotFound {
			t.Errorf("GET alert %s: %d, want 404", x, code)
		}
	}
}
