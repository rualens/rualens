package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/instance"
	"github.com/rualens/rualens/core/internal/notify"
	"github.com/rualens/rualens/core/internal/notify/notifytest"
	"github.com/rualens/rualens/core/internal/settings"
	"github.com/rualens/rualens/core/internal/sources"
	"github.com/rualens/rualens/core/internal/updates"
	"github.com/rualens/rualens/core/internal/version"
)

// testUser creates a user with a verified email address.
func testUser(t *testing.T, pool *pgxpool.Pool, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `INSERT INTO users (issuer, subject, email, email_verified)
		VALUES ('test', $1, $2, true) RETURNING id`, uuid.NewString(), email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, id) })
	return id
}

// doAs calls h as a user signed in with a verified email address.
func doAs(t *testing.T, h http.Handler, user uuid.UUID, email, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Test-User", user.String())
	req.Header.Set("X-Test-Email", email)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestInstanceAdmins(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DELETE FROM instance_admins`); err != nil {
		t.Fatal(err)
	}

	suffix := uuid.NewString()[:8]
	rootEmail := "root-" + suffix + "@example.com"
	otherEmail := "other-" + suffix + "@example.com"
	root := testUser(t, pool, rootEmail)
	other := testUser(t, pool, otherEmail)
	// Other packages' tests may add instance events to the same database.
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM audit_events WHERE org_id IS NULL AND target_id = ANY($1)`,
			[]string{root.String(), other.String()})
	})
	h := testServer(t, pool, &config.Config{AdminEmail: rootEmail})

	isAdmin := func(user uuid.UUID, email string) bool {
		t.Helper()
		var me struct {
			InstanceAdmin bool `json:"instance_admin"`
		}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		req.Header.Set("X-Test-User", user.String())
		req.Header.Set("X-Test-Email", email)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("me: %d %s", rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
			t.Fatal(err)
		}
		return me.InstanceAdmin
	}

	// The user of RUALENS_ADMIN_EMAIL is an administrator without any setup,
	// matched case-insensitively, but only with a verified email.
	if !isAdmin(root, strings.ToUpper(rootEmail)) {
		t.Error("RUALENS_ADMIN_EMAIL user is not an instance administrator")
	}
	if code, _ := do(t, h, root, http.MethodGet, "/api/v1/instance/admins", ``); code != http.StatusForbidden {
		t.Errorf("unverified email: %d, want 403", code)
	}
	if isAdmin(other, otherEmail) {
		t.Error("other user is an instance administrator")
	}
	if code, _ := doAs(t, h, other, otherEmail, http.MethodGet, "/api/v1/instance/admins", ``); code != http.StatusForbidden {
		t.Errorf("other user lists admins: %d, want 403", code)
	}

	// Adding needs a known user with that verified email.
	if code, body := doAs(t, h, root, rootEmail, http.MethodPost, "/api/v1/instance/admins",
		`{"email":"nobody-`+suffix+`@example.com"}`); code != http.StatusNotFound || !strings.Contains(body, "user_not_found") {
		t.Errorf("unknown user: %d %s", code, body)
	}
	if code, body := doAs(t, h, root, rootEmail, http.MethodPost, "/api/v1/instance/admins",
		`{"email":"`+strings.ToUpper(otherEmail)+`"}`); code != http.StatusNoContent {
		t.Fatalf("add: %d %s", code, body)
	}
	if code, body := doAs(t, h, root, rootEmail, http.MethodPost, "/api/v1/instance/admins",
		`{"email":"`+otherEmail+`"}`); code != http.StatusConflict || !strings.Contains(body, "already_admin") {
		t.Errorf("add twice: %d %s", code, body)
	}
	if !isAdmin(other, otherEmail) {
		t.Error("added user is not an instance administrator")
	}

	var list struct {
		AdminEmail string          `json:"admin_email"`
		Admins     []instanceAdmin `json:"admins"`
	}
	code, body := doAs(t, h, other, otherEmail, http.MethodGet, "/api/v1/instance/admins", ``)
	if code != http.StatusOK {
		t.Fatalf("list: %d %s", code, body)
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	if list.AdminEmail != rootEmail || len(list.Admins) != 1 || list.Admins[0].UserID != other ||
		list.Admins[0].AddedBy != rootEmail {
		t.Errorf("list = %+v", list)
	}

	// The change is in the instance audit log, not in any organization's.
	var page auditPage
	if code, body := doJSON(t, h, other, http.MethodGet, "/api/v1/instance/audit-log?actor="+root.String(), ``, &page); code != http.StatusOK {
		t.Fatalf("audit log: %d %s", code, body)
	}
	if len(page.Items) != 1 || page.Items[0].Action != "instance_admin.add" || page.Items[0].TargetID != other.String() ||
		page.Items[0].ActorUserID == nil || *page.Items[0].ActorUserID != root.String() {
		t.Errorf("audit events = %+v", page.Items)
	}

	// Removing: a user not in the table is not found; the last one added can
	// go, since RUALENS_ADMIN_EMAIL remains.
	if code, _ := doAs(t, h, root, rootEmail, http.MethodDelete, "/api/v1/instance/admins/"+root.String(), ``); code != http.StatusNotFound {
		t.Errorf("remove RUALENS_ADMIN_EMAIL user: %d, want 404", code)
	}
	if code, body := doAs(t, h, root, rootEmail, http.MethodDelete, "/api/v1/instance/admins/"+other.String(), ``); code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", code, body)
	}
	if isAdmin(other, otherEmail) {
		t.Error("removed user is still an instance administrator")
	}

	// Without RUALENS_ADMIN_EMAIL, the last administrator stays.
	noEnv := testServer(t, pool, &config.Config{})
	if _, err := pool.Exec(ctx, `INSERT INTO instance_admins (user_id) VALUES ($1)`, other); err != nil {
		t.Fatal(err)
	}
	if code, body := doAs(t, noEnv, other, otherEmail, http.MethodDelete, "/api/v1/instance/admins/"+other.String(), ``); code != http.StatusConflict ||
		!strings.Contains(body, "last_admin") {
		t.Errorf("remove last admin: %d %s", code, body)
	}
	if !isAdmin(other, otherEmail) {
		t.Error("last administrator was removed")
	}
}

func TestInstanceSettings(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	name := "apitest-" + uuid.NewString()[:8]
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM instance_settings WHERE name = $1`, name) })
	lock := "RUALENS_TEST_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
	group := instance.Group{Name: name, Lock: []string{lock}, Fields: []instance.Field{
		{Name: "host", Env: lock},
		{Name: "port", Env: lock + "_PORT", Kind: instance.Int, Default: 25},
		{Name: "password", Env: lock + "_PASSWORD", Secret: true},
	}}
	adminEmail := "settings-" + uuid.NewString()[:8] + "@example.com"
	admin := testUser(t, pool, adminEmail)
	other := testUser(t, pool, "nobody-"+uuid.NewString()[:8]+"@example.com")
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM audit_events WHERE org_id IS NULL AND target_id = $1`, name)
	})
	h := testServer(t, pool, &config.Config{AdminEmail: adminEmail}, func(s *Server) {
		s.instance = instance.NewStore(pool, s.box, group)
	})
	path := "/api/v1/instance/settings/" + name
	get := func() instanceSettings {
		t.Helper()
		code, body := doAs(t, h, admin, adminEmail, http.MethodGet, path, ``)
		if code != http.StatusOK {
			t.Fatalf("get: %d %s", code, body)
		}
		var out instanceSettings
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	if code, _ := do(t, h, other, http.MethodGet, path, ``); code != http.StatusForbidden {
		t.Errorf("other user: %d, want 403", code)
	}
	if code, _ := doAs(t, h, admin, adminEmail, http.MethodGet, "/api/v1/instance/settings/nope", ``); code != http.StatusNotFound {
		t.Errorf("unknown group: %d, want 404", code)
	}
	if st := get(); st.Locked || st.Stored || st.Values["port"] != float64(25) || st.Secrets["password"] || st.Env["host"] != lock {
		t.Errorf("defaults = %+v", st)
	}

	code, body := doAs(t, h, admin, adminEmail, http.MethodPut, path,
		`{"values":{"host":"smtp.example.com","port":587},"secrets":{"password":"hunter2"}}`)
	if code != http.StatusOK || strings.Contains(body, "hunter2") {
		t.Fatalf("save: %d %s", code, body)
	}
	if st := get(); !st.Stored || st.Values["host"] != "smtp.example.com" || !st.Secrets["password"] || st.UpdatedAt == nil {
		t.Errorf("saved = %+v", st)
	}
	if code, body := doAs(t, h, admin, adminEmail, http.MethodPut, path, `{"values":{"port":"x"}}`); code != http.StatusBadRequest {
		t.Errorf("wrong type: %d %s", code, body)
	}

	// The audit log records the change without the secret.
	var raw string
	if err := pool.QueryRow(ctx, `SELECT details::text FROM audit_events WHERE org_id IS NULL AND target_id = $1
		AND action = 'instance_setting.update'`, name).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "hunter2") || !strings.Contains(raw, "password") {
		t.Errorf("audit details = %s", raw)
	}

	// Environment variables lock the group.
	t.Setenv(lock, "env.example.com")
	h = testServer(t, pool, &config.Config{AdminEmail: adminEmail}, func(s *Server) {
		s.instance = instance.NewStore(pool, s.box, group)
	})
	if st := get(); !st.Locked || st.Values["host"] != "env.example.com" || st.Secrets["password"] {
		t.Errorf("locked = %+v", st)
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		if code, body := doAs(t, h, admin, adminEmail, method, path, `{"values":{}}`); code != http.StatusConflict ||
			!strings.Contains(body, "locked") {
			t.Errorf("%s locked: %d %s", method, code, body)
		}
	}

	t.Setenv(lock, "")
	h = testServer(t, pool, &config.Config{AdminEmail: adminEmail}, func(s *Server) {
		s.instance = instance.NewStore(pool, s.box, group)
	})
	if code, body := doAs(t, h, admin, adminEmail, http.MethodDelete, path, ``); code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", code, body)
	}
	if st := get(); st.Stored || st.Values["host"] != "" {
		t.Errorf("after reset = %+v", st)
	}
}

func TestInstanceSMTPTest(t *testing.T) {
	pool := testDB(t)
	adminEmail := "smtp-" + uuid.NewString()[:8] + "@example.com"
	admin := testUser(t, pool, adminEmail)
	other := testUser(t, pool, "nobody-"+uuid.NewString()[:8]+"@example.com")

	// A port nothing listens on, so sending fails at once.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	smtp := config.SMTPConfig{}
	h := testServer(t, pool, &config.Config{AdminEmail: adminEmail}, func(s *Server) {
		s.mailer = notify.NewMailerFrom(func(context.Context) (config.SMTPConfig, error) { return smtp, nil })
	})
	const path = "/api/v1/instance/settings/smtp/test"

	if code, _ := do(t, h, other, http.MethodPost, path, ``); code != http.StatusForbidden {
		t.Errorf("other user: %d, want 403", code)
	}
	if code, body := doAs(t, h, admin, adminEmail, http.MethodPost, path, ``); code != http.StatusBadRequest {
		t.Errorf("no server: %d %s, want 400", code, body)
	}
	smtp = config.SMTPConfig{Host: "127.0.0.1", Port: port, TLS: config.SMTPNoTLS,
		From: &mail.Address{Address: "dmarc@example.com"}}
	code, body := doAs(t, h, admin, adminEmail, http.MethodPost, path, ``)
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || code != http.StatusOK || out.OK || out.Error == "" {
		t.Errorf("unreachable server: %d %s", code, body)
	}

	// The test email reaches the caller.
	port, data := notifytest.SMTP(t, "")
	smtp.Port = port
	code, body = doAs(t, h, admin, adminEmail, http.MethodPost, path, ``)
	if code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("send: %d %s", code, body)
	}
	if msg := <-data; !strings.Contains(msg, "To: <"+adminEmail+">") {
		t.Errorf("message not sent to the caller:\n%s", msg)
	}
}

// TestInstanceOAuthApps checks that a mailbox connector is offered as soon as
// its app is saved, and no longer once it is reset.
func TestInstanceOAuthApps(t *testing.T) {
	if os.Getenv("RUALENS_GOOGLE_CLIENT_ID") != "" {
		t.Skip("RUALENS_GOOGLE_CLIENT_ID locks the google group")
	}
	pool := testDB(t)
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM instance_settings WHERE name = 'google'`)
		pool.Exec(context.Background(), `DELETE FROM audit_events WHERE org_id IS NULL AND target_id = 'google'`)
	})
	adminEmail := "oauth-" + uuid.NewString()[:8] + "@example.com"
	admin := testUser(t, pool, adminEmail)
	var srv *Server
	h := testServer(t, pool, &config.Config{AdminEmail: adminEmail}, func(s *Server) {
		s.sources = sources.NewRegistryFrom("", s.instance.OAuthOptions)
		srv = s
	})
	// The kinds /api/v1/config offers.
	kinds := func() string {
		t.Helper()
		k, err := srv.sources.Kinds(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(k, ",")
	}
	const path = "/api/v1/instance/settings/google"
	doAs(t, h, admin, adminEmail, http.MethodDelete, path, ``)
	if got := kinds(); got != "imap" {
		t.Errorf("before = %s, want imap", got)
	}
	if code, body := doAs(t, h, admin, adminEmail, http.MethodPut, path, `{"values":{"client_id":"id"}}`); code != http.StatusBadRequest {
		t.Errorf("without a secret: %d %s, want 400", code, body)
	}
	if code, body := doAs(t, h, admin, adminEmail, http.MethodPut, path,
		`{"values":{"client_id":"id.apps.googleusercontent.com"},"secrets":{"client_secret":"s3cret"}}`); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	if got := kinds(); got != "imap,gmail" {
		t.Errorf("after save = %s, want imap,gmail", got)
	}
	if code, body := doAs(t, h, admin, adminEmail, http.MethodDelete, path, ``); code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", code, body)
	}
	if got := kinds(); got != "imap" {
		t.Errorf("after reset = %s, want imap", got)
	}
}

// TestInstanceOrgCreation checks the organization creation modes.
func TestInstanceOrgCreation(t *testing.T) {
	if os.Getenv("RUALENS_ALLOW_ORG_CREATION") != "" {
		t.Skip("RUALENS_ALLOW_ORG_CREATION locks the organizations group")
	}
	pool := testDB(t)
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM instance_settings WHERE name = 'organizations'`)
		pool.Exec(context.Background(), `DELETE FROM audit_events WHERE org_id IS NULL AND target_id = 'organizations'`)
	})
	adminEmail := "orgs-" + uuid.NewString()[:8] + "@example.com"
	admin := testUser(t, pool, adminEmail)
	userEmail := "user-" + uuid.NewString()[:8] + "@example.com"
	user := testUser(t, pool, userEmail)
	h := testServer(t, pool, &config.Config{AdminEmail: adminEmail})
	const path = "/api/v1/instance/settings/organizations"
	canCreate := func(id uuid.UUID, email string) bool {
		t.Helper()
		code, body := doAs(t, h, id, email, http.MethodGet, "/api/v1/me", ``)
		if code != http.StatusOK {
			t.Fatalf("me: %d %s", code, body)
		}
		return strings.Contains(body, `"org_creation":true`)
	}
	create := func(id uuid.UUID, email string) int {
		t.Helper()
		code, body := doAs(t, h, id, email, http.MethodPost, "/api/v1/orgs", `{"name":"Created"}`)
		if code == http.StatusCreated {
			var org orgSummary
			if err := json.Unmarshal([]byte(body), &org); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, org.ID) })
		}
		return code
	}

	if code, body := doAs(t, h, admin, adminEmail, http.MethodPut, path, `{"values":{"creation":"admins"}}`); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	if canCreate(user, userEmail) || !canCreate(admin, adminEmail) {
		t.Error("admins only: me.org_creation is wrong")
	}
	if code := create(user, userEmail); code != http.StatusForbidden {
		t.Errorf("admins only, user: %d, want 403", code)
	}
	if code := create(admin, adminEmail); code != http.StatusCreated {
		t.Errorf("admins only, administrator: %d, want 201", code)
	}

	doAs(t, h, admin, adminEmail, http.MethodPut, path, `{"values":{"creation":"nobody"}}`)
	if code := create(admin, adminEmail); code != http.StatusForbidden {
		t.Errorf("nobody, administrator: %d, want 403", code)
	}
	if code, _ := doAs(t, h, admin, adminEmail, http.MethodPut, path, `{"values":{"creation":"some"}}`); code != http.StatusBadRequest {
		t.Errorf("unknown mode: %d, want 400", code)
	}
	if code, body := doAs(t, h, admin, adminEmail, http.MethodDelete, path, ``); code != http.StatusNoContent {
		t.Fatalf("reset: %d %s", code, body)
	}
	if code := create(user, userEmail); code != http.StatusCreated {
		t.Errorf("everyone, user: %d, want 201", code)
	}
}

func TestInstanceUpdate(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM settings WHERE key = 'updates.releases'`) })
	if _, err := pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('updates.releases', $1)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`,
		`{"releases":[
			{"version":"v9.1.0","date":"2027-02-01","url":"https://www.rualens.app/changelog#v9.1.0","severity":null,"security":[]},
			{"version":"v9.0.1","date":"2027-01-15","url":"https://www.rualens.app/changelog#v9.0.1","severity":"high",
				"security":[{"severity":"high","text":"A fix.","url":"https://github.com/advisories/GHSA-aaaa-bbbb-cccc"}]},
			{"version":"v9.0.0","date":"2027-01-01","url":"https://www.rualens.app/changelog#v9.0.0","severity":"low",
				"security":[{"severity":"low","text":"Another fix."}]}
		],"etag":"\"x\"","checked_at":"2026-12-01T00:00:00Z"}`); err != nil {
		t.Fatal(err)
	}
	old := version.Version
	version.Version = "v9.0.0"
	t.Cleanup(func() { version.Version = old })
	adminEmail := "update-" + uuid.NewString()[:8] + "@example.com"
	admin := testUser(t, pool, adminEmail)
	other := testUser(t, pool, "nobody-"+uuid.NewString()[:8]+"@example.com")
	const path = "/api/v1/instance/update"

	h := testServer(t, pool, &config.Config{AdminEmail: adminEmail, UpdateCheck: true})
	if code, _ := do(t, h, other, http.MethodGet, path, ``); code != http.StatusForbidden {
		t.Errorf("other user: %d, want 403", code)
	}
	code, body := doAs(t, h, admin, adminEmail, http.MethodGet, path, ``)
	var out struct {
		Available bool    `json:"available"`
		Severity  *string `json:"severity"`
		Latest    struct {
			Version   string `json:"version"`
			URL       string `json:"url"`
			CheckedAt string `json:"checked_at"`
		} `json:"latest"`
		Releases []struct {
			Version  string `json:"version"`
			Security []struct {
				Text string `json:"text"`
			} `json:"security"`
		} `json:"releases"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	// A security release between the running one and the latest counts.
	if code != http.StatusOK || !out.Available || out.Severity == nil || *out.Severity != "high" ||
		out.Latest.Version != "v9.1.0" || out.Latest.CheckedAt == "" || len(out.Releases) != 2 ||
		out.Releases[1].Version != "v9.0.1" || len(out.Releases[1].Security) != 1 {
		t.Errorf("newer releases: %d %s", code, body)
	}

	version.Version = "v9.1.0"
	code, body = doAs(t, h, admin, adminEmail, http.MethodGet, path, ``)
	if code != http.StatusOK || !strings.Contains(body, `"available":false`) || !strings.Contains(body, `"severity":null`) ||
		!strings.Contains(body, `"releases":[]`) {
		t.Errorf("up to date: %d %s", code, body)
	}

	h = testServer(t, pool, &config.Config{AdminEmail: adminEmail})
	code, body = doAs(t, h, admin, adminEmail, http.MethodGet, path, ``)
	if code != http.StatusOK || !strings.Contains(body, `"latest":null`) || !strings.Contains(body, `"check":false`) {
		t.Errorf("checks off: %d %s", code, body)
	}
}

// TestZitadelConsoleURL checks that only the administrator of the bundled
// Zitadel gets the address of its console.
func TestZitadelConsoleURL(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	st := settings.New(pool)
	prev, err := st.Get(ctx, settings.KeyOIDCClientID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Set(ctx, settings.KeyOIDCClientID, "client-from-bootstrap"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Set(context.Background(), settings.KeyOIDCClientID, prev) })
	suffix := uuid.NewString()[:8]
	rootEmail, otherEmail := "root-"+suffix+"@example.com", "other-"+suffix+"@example.com"
	root, other := testUser(t, pool, rootEmail), testUser(t, pool, otherEmail)
	if _, err := pool.Exec(ctx, `INSERT INTO instance_admins (user_id) VALUES ($1)`, other); err != nil {
		t.Fatal(err)
	}
	console := func(cfg *config.Config, id uuid.UUID, email string) string {
		t.Helper()
		var me struct {
			Console string `json:"zitadel_console_url"`
		}
		code, body := doAs(t, testServer(t, pool, cfg), id, email, http.MethodGet, "/api/v1/me", ``)
		if code != http.StatusOK || json.Unmarshal([]byte(body), &me) != nil {
			t.Fatalf("me: %d %s", code, body)
		}
		return me.Console
	}
	bundled := &config.Config{AdminEmail: rootEmail, OIDC: config.OIDCConfig{Issuer: "https://auth.example.com/"}}
	if got := console(bundled, root, rootEmail); got != "https://auth.example.com/ui/console" {
		t.Errorf("administrator: %q", got)
	}
	if got := console(bundled, other, otherEmail); got != "" {
		t.Errorf("other instance administrator: %q", got)
	}
	external := &config.Config{AdminEmail: rootEmail, OIDC: config.OIDCConfig{Issuer: "https://idp.example.com", ClientID: "rualens"}}
	if got := console(external, root, rootEmail); got != "" {
		t.Errorf("another OIDC provider: %q", got)
	}
}

func TestInstanceSecurityEmails(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	suffix := uuid.NewString()[:8]
	rootEmail := "root-" + suffix + "@example.com"
	otherEmail := "other-" + suffix + "@example.com"
	root := testUser(t, pool, rootEmail)
	other := testUser(t, pool, otherEmail)
	if _, err := pool.Exec(ctx, `INSERT INTO instance_admins (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, other); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		pool.Exec(bg, `DELETE FROM settings WHERE key = $1`, updates.AdminEmailSecurityKey)
		pool.Exec(bg, `DELETE FROM audit_events WHERE org_id IS NULL AND action = 'instance_admin.security_emails'
			AND details->>'email' = ANY($1)`, []string{rootEmail, otherEmail})
	})
	pool.Exec(ctx, `DELETE FROM settings WHERE key = $1`, updates.AdminEmailSecurityKey)
	h := testServer(t, pool, &config.Config{AdminEmail: rootEmail})

	type list struct {
		AdminEmailSecurity bool            `json:"admin_email_security_emails"`
		Admins             []instanceAdmin `json:"admins"`
		Locked             bool            `json:"security_emails_locked"`
		Env                string          `json:"security_emails_env"`
	}
	get := func(h http.Handler) (list, instanceAdmin) {
		t.Helper()
		code, body := doAs(t, h, root, rootEmail, http.MethodGet, "/api/v1/instance/admins", ``)
		if code != http.StatusOK {
			t.Fatalf("list: %d %s", code, body)
		}
		var l list
		if err := json.Unmarshal([]byte(body), &l); err != nil {
			t.Fatal(err)
		}
		for _, a := range l.Admins {
			if a.UserID == other {
				return l, a
			}
		}
		t.Fatalf("other admin missing: %s", body)
		return l, instanceAdmin{}
	}

	// By default only the RUALENS_ADMIN_EMAIL administrator receives them.
	l, o := get(h)
	if !l.AdminEmailSecurity || o.SecurityEmails || l.Locked || l.Env != "RUALENS_SECURITY_NOTIFY_EMAILS" {
		t.Errorf("default: %+v %+v", l, o)
	}
	for _, c := range []struct{ path, body string }{
		{"/api/v1/instance/admin-email", `{"security_emails":false}`},
		{"/api/v1/instance/admins/" + other.String(), `{"security_emails":true}`},
	} {
		if code, body := doAs(t, h, root, rootEmail, http.MethodPatch, c.path, c.body); code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", c.path, code, body)
		}
	}
	l, o = get(h)
	if l.AdminEmailSecurity || !o.SecurityEmails {
		t.Errorf("changed: %+v %+v", l, o)
	}
	if code, _ := doAs(t, h, root, rootEmail, http.MethodPatch, "/api/v1/instance/admins/"+other.String(), `{}`); code != http.StatusBadRequest {
		t.Errorf("no value: %d, want 400", code)
	}
	if code, _ := doAs(t, h, root, rootEmail, http.MethodPatch, "/api/v1/instance/admins/"+root.String(), `{"security_emails":true}`); code != http.StatusNotFound {
		t.Errorf("not an added admin: %d, want 404", code)
	}
	var page auditPage
	if code, body := doJSON(t, h, other, http.MethodGet, "/api/v1/instance/audit-log?action=instance_admin.security_emails&actor="+root.String(), ``, &page); code != http.StatusOK {
		t.Fatalf("audit log: %d %s", code, body)
	}
	if len(page.Items) != 2 {
		t.Errorf("audit events = %+v", page.Items)
	}

	// The variable decides and locks the switches.
	locked := testServer(t, pool, &config.Config{AdminEmail: rootEmail, SecurityNotifyEmails: []string{strings.ToUpper(rootEmail)}})
	l, o = get(locked)
	if !l.Locked || !l.AdminEmailSecurity || o.SecurityEmails {
		t.Errorf("locked: %+v %+v", l, o)
	}
	if code, body := doAs(t, locked, root, rootEmail, http.MethodPatch, "/api/v1/instance/admin-email", `{"security_emails":true}`); code != http.StatusConflict ||
		!strings.Contains(body, "locked") {
		t.Errorf("locked change: %d %s", code, body)
	}
	// Without RUALENS_ADMIN_EMAIL there is no such administrator.
	if code, _ := doAs(t, testServer(t, pool, &config.Config{}), other, otherEmail, http.MethodPatch, "/api/v1/instance/admin-email",
		`{"security_emails":true}`); code != http.StatusNotFound {
		t.Errorf("no RUALENS_ADMIN_EMAIL: %d, want 404", code)
	}
}
