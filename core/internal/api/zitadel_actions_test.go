package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/settings"
)

func signAction(key string, body []byte, at time.Time) string {
	ts := fmt.Sprint(at.Unix())
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(ts + "." + string(body)))
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestValidActionSignature(t *testing.T) {
	now := time.Now()
	body := []byte(`{"a":1}`)
	if !validActionSignature(signAction("k", body, now), body, "k", now) {
		t.Error("valid signature rejected")
	}
	for name, h := range map[string]string{
		"wrong key":  signAction("other", body, now),
		"stale":      signAction("k", body, now.Add(-10*time.Minute)),
		"future":     signAction("k", body, now.Add(10*time.Minute)),
		"empty":      "",
		"no v1":      "t=" + fmt.Sprint(now.Unix()),
		"wrong body": signAction("k", []byte(`{"a":2}`), now),
	} {
		if validActionSignature(h, body, "k", now) {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestZitadelActions(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	st := settings.New(pool)
	if err := st.Set(ctx, settings.KeyZitadelActions,
		`{"events":{"id":"1","signing_key":"events-key"},"claims":{"id":"2","signing_key":"claims-key"}}`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Set(context.Background(), settings.KeyZitadelActions, "") })
	h := testServer(t, pool, &config.Config{IdPs: config.IdPConfig{GroupsClaim: "groups"}})
	idp, ext, zuser := uuid.NewString(), uuid.NewString(), uuid.NewString()
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM zitadel_idp_groups WHERE idp_id = $1`, idp) })

	post := func(path, key string, payload any) (int, string) {
		t.Helper()
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/zitadel/actions/"+path, strings.NewReader(string(body)))
		req.Header.Set("ZITADEL-Signature", signAction(key, body, time.Now()))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	claims := func() string {
		t.Helper()
		code, body := post("claims", "claims-key", map[string]any{"function": "function/preaccesstoken",
			"user": map[string]any{"id": zuser}})
		if code != http.StatusOK {
			t.Fatalf("claims: %d %s", code, body)
		}
		return strings.TrimSpace(body)
	}
	intent := func(userID string, raw map[string]any, idToken string) {
		t.Helper()
		resp := map[string]any{"idpInformation": map[string]any{"idpId": idp, "userId": ext, "rawInformation": raw,
			"oauth": map[string]any{"idToken": idToken}}}
		if userID != "" {
			resp["userId"] = userID
		}
		code, body := post("events", "events-key", map[string]any{
			"fullMethod": "/zitadel.user.v2.UserService/RetrieveIdentityProviderIntent",
			"request":    map[string]any{"idpIntentId": "1"}, "response": resp})
		if code != http.StatusOK {
			t.Fatalf("intent: %d %s", code, body)
		}
	}

	// Signatures are required and checked against the target's own key.
	if code, _ := post("claims", "events-key", map[string]any{}); code != http.StatusUnauthorized {
		t.Errorf("claims signed with the events key: %d, want 401", code)
	}

	// First sign-in: the groups wait for the user to be created.
	intent("", map[string]any{"sub": ext, "groups": []string{"secops", "staff"}}, "")
	if got := claims(); got != `{}` {
		t.Errorf("claims before the user exists: %s", got)
	}
	code, body := post("events", "events-key", map[string]any{
		"fullMethod": "/zitadel.user.v2.UserService/CreateUser",
		"request": map[string]any{"organizationId": "o", "human": map[string]any{
			"idpLinks": []any{map[string]any{"idpId": idp, "userId": ext, "userName": "alice"}}}},
		"response": map[string]any{"id": zuser}})
	if code != http.StatusOK {
		t.Fatalf("create user: %d %s", code, body)
	}
	if got := claims(); got != `{"append_claims":[{"key":"groups","value":["secops","staff"]}]}` {
		t.Errorf("claims after creation: %s", got)
	}

	// Later sign-ins replace the groups; ID token claims count too.
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"groups":["from-id-token"]}`))
	intent(zuser, map[string]any{"sub": ext}, "e30."+payload+".sig")
	if got := claims(); got != `{"append_claims":[{"key":"groups","value":["from-id-token"]}]}` {
		t.Errorf("claims from the ID token: %s", got)
	}
	intent(zuser, map[string]any{"sub": ext}, "")
	if got := claims(); got != `{"append_claims":[{"key":"groups","value":[]}]}` {
		t.Errorf("claims without groups: %s", got)
	}
}

// TestZitadelActionRegistration checks which user creations the sign-up
// check lets through in each registration mode.
func TestZitadelActionRegistration(t *testing.T) {
	if os.Getenv("RUALENS_REGISTRATION") != "" {
		t.Skip("RUALENS_REGISTRATION locks the registration group")
	}
	pool := testDB(t)
	ctx := context.Background()
	st := settings.New(pool)
	if err := st.Set(ctx, settings.KeyZitadelActions,
		`{"registration":{"id":"3","signing_key":"reg-key"},"login_client_id":"login"}`); err != nil {
		t.Fatal(err)
	}
	adminEmail := "reg-" + uuid.NewString()[:8] + "@example.com"
	admin := testUser(t, pool, adminEmail)
	org, _ := testOrg(t, pool)
	invited := "invited-" + uuid.NewString()[:8] + "@example.com"
	idp, ext, group := uuid.NewString(), uuid.NewString(), "reg-"+uuid.NewString()[:8]
	if _, err := pool.Exec(ctx, `INSERT INTO invitations (org_id, email, role, expires_at) VALUES ($1, $2, 'viewer', now() + interval '1 day')`,
		org, invited); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO group_role_mappings (org_id, group_name, role) VALUES ($1, $2, 'viewer')`, org, group); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO zitadel_idp_groups (idp_id, external_user_id, groups) VALUES ($1, $2, $3)`,
		idp, ext, []string{"other", group}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		st.Set(ctx, settings.KeyZitadelActions, "")
		pool.Exec(ctx, `DELETE FROM zitadel_idp_groups WHERE idp_id = $1`, idp)
		pool.Exec(ctx, `DELETE FROM instance_settings WHERE name = 'registration'`)
		pool.Exec(ctx, `DELETE FROM audit_events WHERE org_id IS NULL AND target_id = 'registration'`)
	})
	h := testServer(t, pool, &config.Config{AdminEmail: adminEmail})

	check := func(caller string, request map[string]any) int {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"fullMethod": "/zitadel.user.v2.UserService/AddHumanUser",
			"userID": caller, "request": request})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/zitadel/actions/registration", strings.NewReader(string(body)))
		req.Header.Set("ZITADEL-Signature", signAction("reg-key", body, time.Now()))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	setMode := func(mode string) {
		t.Helper()
		if code, body := doAs(t, h, admin, adminEmail, http.MethodPut, "/api/v1/instance/settings/registration",
			`{"values":{"mode":"`+mode+`"}}`); code != http.StatusOK {
			t.Fatalf("save %s: %d %s", mode, code, body)
		}
	}
	byEmail := func(email string) map[string]any { return map[string]any{"email": map[string]any{"email": email}} }
	byIdP := map[string]any{"human": map[string]any{"email": map[string]any{"email": "someone@example.com"},
		"idpLinks": []any{map[string]any{"idpId": idp, "userId": ext}}}}
	stranger := byEmail("stranger@example.com")

	if code := check("login", stranger); code != http.StatusOK {
		t.Errorf("open by default: %d", code)
	}
	setMode("invited")
	for name, c := range map[string]struct {
		caller  string
		request map[string]any
		want    int
	}{
		"invited":                {"login", byEmail(strings.ToUpper(invited)), http.StatusOK},
		"stranger":               {"login", stranger, http.StatusForbidden},
		"mapped group":           {"login", byIdP, http.StatusOK},
		"created in the console": {"console-admin", stranger, http.StatusOK},
	} {
		if code := check(c.caller, c.request); code != c.want {
			t.Errorf("invited, %s: %d, want %d", name, code, c.want)
		}
	}
	setMode("closed")
	if code := check("login", byEmail(invited)); code != http.StatusForbidden {
		t.Errorf("closed, invited: %d, want 403", code)
	}
	if code := check("console-admin", stranger); code != http.StatusOK {
		t.Errorf("closed, console: %d, want 200", code)
	}
	if code, _ := doAs(t, h, admin, adminEmail, http.MethodPut, "/api/v1/instance/settings/registration",
		`{"values":{"mode":"some"}}`); code != http.StatusBadRequest {
		t.Errorf("unknown mode: %d, want 400", code)
	}
}
