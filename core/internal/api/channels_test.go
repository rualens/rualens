package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/alerts"
	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/crypto"
	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/notify"
	"github.com/rualens/rualens/core/internal/sources"
)

// testDB connects to RUALENS_TEST_DATABASE_URL and applies migrations. Tests
// using it are skipped when the variable is not set.
func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("RUALENS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("RUALENS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

// testOrg creates an organization with one member per role and returns the
// org id and the user ids by role name.
func testOrg(t *testing.T, pool *pgxpool.Pool) (uuid.UUID, map[string]uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('test') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	users := map[string]uuid.UUID{}
	for _, role := range []string{"viewer", "admin", "owner"} {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (issuer, subject) VALUES ('test', $1) RETURNING id`,
			uuid.NewString()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $2, $3)`,
			orgID, id, role); err != nil {
			t.Fatal(err)
		}
		users[role] = id
	}
	t.Cleanup(func() {
		ctx := context.Background()
		pool.Exec(ctx, `DELETE FROM organizations WHERE id = $1`, orgID)
		for _, id := range users {
			pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
		}
	})
	return orgID, users
}

// testServer returns a handler that authenticates the user whose id is in
// the X-Test-User header, or the API token in the Authorization header. opts
// adjust the server before routes are built.
func testServer(t *testing.T, pool *pgxpool.Pool, cfg *config.Config, opts ...func(*Server)) http.Handler {
	t.Helper()
	box, err := crypto.NewBox(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, pool, nil, box, nil, nil, nil, notify.NewWebhookSender(true), alerts.NewRegistry(),
		sources.NewRegistry(sources.OAuthOptions{}))
	// Email follows cfg.SMTP, not the instance settings every test shares.
	s.mailer = notify.NewMailer(cfg.SMTP)
	for _, opt := range opts {
		opt(s)
	}
	return s.routes(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
				r, err := s.withAPIToken(r, token)
				if err != nil {
					writeError(w, r, err)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			id, err := uuid.Parse(r.Header.Get("X-Test-User"))
			if err != nil {
				writeError(w, r, errUnauthorized)
				return
			}
			// X-Test-Email signs in with a verified email address.
			u := &auth.User{ID: id, Email: r.Header.Get("X-Test-Email"), EmailVerified: r.Header.Get("X-Test-Email") != ""}
			next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
		})
	})
}

func do(t *testing.T, h http.Handler, user uuid.UUID, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Test-User", user.String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 && strings.HasPrefix(strings.TrimSpace(rec.Body.String()), "{") {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s: decode %q: %v", method, path, rec.Body, err)
		}
	}
	return rec.Code, out
}

// doJSON is like do but decodes the response into out.
func doJSON(t *testing.T, h http.Handler, user uuid.UUID, method, path, body string, out any) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Test-User", user.String())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code < 300 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: decode %q: %v", method, path, rec.Body, err)
		}
	}
	return rec.Code, rec.Body.String()
}

func TestChannels(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{SMTP: config.SMTPConfig{Host: "smtp.example.com"}})
	base := "/api/v1/orgs/" + orgID.String() + "/notification-channels"
	admin, viewer := users["admin"], users["viewer"]

	// Nothing listens on port 1, so test deliveries fail quickly.
	webhook := `{"name":"Hooks","kind":"webhook","config":{"url":"http://127.0.0.1:1"},"secret":{"signing_secret":"0123456789abcdef"}}`
	code, created := do(t, h, admin, http.MethodPost, base, webhook)
	if code != http.StatusCreated {
		t.Fatalf("create webhook = %d %v", code, created)
	}
	// A secret chosen by the user is never returned.
	if created["has_secret"] != true || created["secret"] != nil || created["signing_secret"] != nil {
		t.Errorf("created = %v, want has_secret and no secret", created)
	}
	id := created["id"].(string)

	var stored []byte
	if err := pool.QueryRow(context.Background(), `SELECT secret FROM notification_channels WHERE id = $1`, id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte("0123456789abcdef")) {
		t.Error("secret is stored in plain text")
	}

	code, created = do(t, h, admin, http.MethodPost, base,
		`{"name":"Ops","kind":"email","config":{"recipients":["Ops <ops@example.com>"]}}`)
	if code != http.StatusCreated {
		t.Fatalf("create email = %d %v", code, created)
	}
	if got := created["config"].(map[string]any)["recipients"].([]any); len(got) != 1 || got[0] != "ops@example.com" {
		t.Errorf("recipients = %v", got)
	}
	if created["has_secret"] != false {
		t.Errorf("email channel has_secret = %v", created["has_secret"])
	}

	code, updated := do(t, h, admin, http.MethodPatch, base+"/"+id, `{"name":"Renamed"}`)
	if code != http.StatusOK || updated["name"] != "Renamed" || updated["has_secret"] != true {
		t.Errorf("update = %d %v", code, updated)
	}

	if code, out := do(t, h, viewer, http.MethodGet, base, ""); code != http.StatusOK {
		t.Errorf("viewer list = %d %v", code, out)
	}

	// The test endpoint reports delivery failures in the body.
	code, out := do(t, h, admin, http.MethodPost, base+"/"+id+"/test", "")
	if code != http.StatusOK || out["ok"] != false || out["error"] == "" {
		t.Errorf("test unreachable webhook = %d %v", code, out)
	}

	if code, out := do(t, h, admin, http.MethodDelete, base+"/"+id, ""); code != http.StatusNoContent {
		t.Errorf("delete = %d %v", code, out)
	}
	if code, _ := do(t, h, admin, http.MethodDelete, base+"/"+id, ""); code != http.StatusNotFound {
		t.Errorf("second delete = %d, want 404", code)
	}
}

func TestChannelsValidation(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String() + "/notification-channels"
	admin := users["admin"]

	tests := []struct {
		name string
		body string
		want string
	}{
		{"missing name", `{"kind":"webhook","config":{"url":"https://example.com"},"secret":{"signing_secret":"0123456789abcdef"}}`, "name is required"},
		{"blank name", `{"name":" ","kind":"webhook","config":{"url":"https://example.com"},"secret":{"signing_secret":"0123456789abcdef"}}`, "name must be"},
		{"unknown kind", `{"name":"x","kind":"sms","config":{}}`, "unknown channel kind"},
		{"bad url", `{"name":"x","kind":"webhook","config":{"url":"ftp://example.com"},"secret":{"signing_secret":"0123456789abcdef"}}`, "http or https"},
		{"empty secret", `{"name":"x","kind":"webhook","config":{"url":"https://example.com"},"secret":{}}`, "signing_secret"},
		{"rotate on create", `{"name":"x","kind":"webhook","config":{"url":"https://example.com"},"rotate_secret":true}`, "only valid when updating"},
		{"email without smtp", `{"name":"x","kind":"email","config":{"recipients":["a@example.com"]}}`, "email is not configured"},
		{"unknown field", `{"name":"x","kind":"webhook","url":"https://example.com"}`, "invalid JSON body"},
		{"chat without url", `{"name":"x","kind":"slack","config":{}}`, "url of the incoming webhook is required"},
		{"chat other host", `{"name":"x","kind":"discord","config":{},"secret":{"url":"https://example.com/api/webhooks/1"}}`, "Discord"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out := do(t, h, admin, http.MethodPost, base, tt.body)
			if code != http.StatusBadRequest {
				t.Fatalf("code = %d %v, want 400", code, out)
			}
			msg := out["error"].(map[string]any)["message"].(string)
			if !strings.Contains(msg, tt.want) {
				t.Errorf("message = %q, want %q", msg, tt.want)
			}
		})
	}

	code, created := do(t, h, admin, http.MethodPost, base,
		`{"name":"Hooks","kind":"webhook","config":{"url":"https://hooks.example.com"},"secret":{"signing_secret":"0123456789abcdef"}}`)
	if code != http.StatusCreated {
		t.Fatalf("create = %d %v", code, created)
	}
	id := created["id"].(string)
	for body, want := range map[string]string{
		`{"kind":"email"}`:                          "cannot be changed",
		`{"config":{"url":"mailto:a@example.com"}}`: "http or https",
		`{"secret":{"signing_secret":"short"}}`:     "signing_secret",
		`{"name":""}`:                               "name must be",
		`{"rotate_secret":true,"secret":{"signing_secret":"0123456789abcdef"}}`: "cannot be combined",
	} {
		code, out := do(t, h, admin, http.MethodPatch, base+"/"+id, body)
		if code != http.StatusBadRequest || !strings.Contains(out["error"].(map[string]any)["message"].(string), want) {
			t.Errorf("PATCH %s = %d %v, want 400 %q", body, code, out, want)
		}
	}
}

func TestChannelsRoleGating(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String() + "/notification-channels"

	code, created := do(t, h, users["owner"], http.MethodPost, base,
		`{"name":"Hooks","kind":"webhook","config":{"url":"https://hooks.example.com"},"secret":{"signing_secret":"0123456789abcdef"}}`)
	if code != http.StatusCreated {
		t.Fatalf("owner create = %d %v", code, created)
	}
	item := base + "/" + created["id"].(string)

	viewer := users["viewer"]
	for _, req := range []struct{ method, path, body string }{
		{http.MethodPost, base, `{"name":"x","kind":"webhook","config":{"url":"https://example.com"},"secret":{"signing_secret":"0123456789abcdef"}}`},
		{http.MethodPatch, item, `{"name":"x"}`},
		{http.MethodDelete, item, ""},
		{http.MethodPost, item + "/test", ""},
	} {
		if code, out := do(t, h, viewer, req.method, req.path, req.body); code != http.StatusForbidden {
			t.Errorf("viewer %s %s = %d %v, want 403", req.method, req.path, code, out)
		}
	}

	// Non-members cannot tell whether the organization exists.
	outsider := users["admin"]
	if _, err := pool.Exec(context.Background(), `DELETE FROM memberships WHERE user_id = $1`, outsider); err != nil {
		t.Fatal(err)
	}
	if code, _ := do(t, h, outsider, http.MethodGet, base, ""); code != http.StatusNotFound {
		t.Errorf("non-member list = %d, want 404", code)
	}
}

func TestChannelsGeneratedSecret(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{SMTP: config.SMTPConfig{Host: "smtp.example.com"}})
	base := "/api/v1/orgs/" + orgID.String() + "/notification-channels"
	admin := users["admin"]

	code, created := do(t, h, admin, http.MethodPost, base,
		`{"name":"Hooks","kind":"webhook","config":{"url":"https://hooks.example.com"}}`)
	if code != http.StatusCreated {
		t.Fatalf("create = %d %v", code, created)
	}
	first, _ := created["signing_secret"].(string)
	if len(first) != 64 || created["has_secret"] != true {
		t.Fatalf("created = %v, want a generated 64-character secret", created)
	}
	item := base + "/" + created["id"].(string)

	// The secret is shown only once.
	if code, out := do(t, h, admin, http.MethodPatch, item, `{"name":"Renamed"}`); code != http.StatusOK || out["signing_secret"] != nil {
		t.Errorf("update = %d %v, want no secret", code, out)
	}

	code, rotated := do(t, h, admin, http.MethodPatch, item, `{"rotate_secret":true}`)
	if code != http.StatusOK {
		t.Fatalf("rotate = %d %v", code, rotated)
	}
	if second, _ := rotated["signing_secret"].(string); len(second) != 64 || second == first {
		t.Errorf("rotated secret = %q, want a new 64-character secret", second)
	}

	code, email := do(t, h, admin, http.MethodPost, base,
		`{"name":"Ops","kind":"email","config":{"recipients":["ops@example.com"]}}`)
	if code != http.StatusCreated || email["signing_secret"] != nil {
		t.Fatalf("create email = %d %v", code, email)
	}
	code, out := do(t, h, admin, http.MethodPatch, base+"/"+email["id"].(string), `{"rotate_secret":true}`)
	if code != http.StatusBadRequest || !strings.Contains(out["error"].(map[string]any)["message"].(string), "only webhook") {
		t.Errorf("rotate email = %d %v, want 400", code, out)
	}
}

func TestChannelsTestWebhook(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String() + "/notification-channels"
	admin := users["admin"]

	status := http.StatusNoContent
	var got *http.Request
	var gotBody []byte
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
	}))
	defer receiver.Close()

	code, created := do(t, h, admin, http.MethodPost, base,
		`{"name":"Hooks","kind":"webhook","config":{"url":"`+receiver.URL+`"},"secret":{"signing_secret":"0123456789abcdef"}}`)
	if code != http.StatusCreated {
		t.Fatalf("create = %d %v", code, created)
	}
	test := base + "/" + created["id"].(string) + "/test"

	if code, out := do(t, h, admin, http.MethodPost, test, ""); code != http.StatusOK || out["ok"] != true {
		t.Fatalf("test = %d %v", code, out)
	}
	ts, _ := strconv.ParseInt(got.Header.Get("X-RuaLens-Timestamp"), 10, 64)
	if got.Header.Get("X-RuaLens-Signature") != notify.Sign("0123456789abcdef", ts, gotBody) {
		t.Error("signature does not verify")
	}
	var ev notify.Event
	if err := json.Unmarshal(gotBody, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Type != notify.EventTest || ev.Org.ID != orgID || ev.Org.Name != "test" || string(ev.Data) != `{"channel":"Hooks"}` {
		t.Errorf("event = %+v", ev)
	}

	status = http.StatusUnauthorized
	if code, out := do(t, h, admin, http.MethodPost, test, ""); code != http.StatusOK || out["ok"] != false ||
		!strings.Contains(out["error"].(string), "401") {
		t.Errorf("test rejected = %d %v", code, out)
	}
}

func TestChannelsChat(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String() + "/notification-channels"
	code, out := do(t, h, users["admin"], http.MethodPost, base,
		`{"name":"Team chat","kind":"teams","config":{"language":"it"},"secret":{"url":"https://x.westeurope.logic.azure.com/workflows/1?sig=s"}}`)
	if code != http.StatusCreated || out["has_secret"] != true || out["config"].(map[string]any)["language"] != "it" {
		t.Fatalf("create = %d %v", code, out)
	}
	if _, ok := out["signing_secret"]; ok {
		t.Errorf("chat channel got a signing secret: %v", out)
	}
	id := out["id"].(string)
	var sealed []byte
	if err := pool.QueryRow(context.Background(), `SELECT secret FROM notification_channels WHERE id = $1`, id).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "logic.azure.com") {
		t.Error("the webhook URL is stored in clear")
	}
	// The URL can be kept while the language changes, or replaced.
	if code, out := do(t, h, users["admin"], http.MethodPatch, base+"/"+id, `{"config":{}}`); code != http.StatusOK {
		t.Errorf("update = %d %v", code, out)
	}
	if code, out := do(t, h, users["admin"], http.MethodPatch, base+"/"+id, `{"secret":{"url":"https://hooks.slack.com/services/x"}}`); code != http.StatusBadRequest {
		t.Errorf("update with a Slack URL = %d %v", code, out)
	}
	if code, out := do(t, h, users["admin"], http.MethodPatch, base+"/"+id, `{"rotate_secret":true}`); code != http.StatusBadRequest {
		t.Errorf("rotate = %d %v", code, out)
	}
}
