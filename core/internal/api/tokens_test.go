package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
)

// doToken calls the API with a bearer API token.
func doToken(t *testing.T, h http.Handler, token, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if strings.HasPrefix(rec.Body.String(), "{") {
		json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec.Code, out
}

func TestAPITokens(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	otherOrg, _ := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{AllowOrgCreation: true})
	base := "/api/v1/orgs/" + orgID.String()

	if code, _ := do(t, h, users["viewer"], http.MethodGet, base+"/api-tokens", ``); code != http.StatusForbidden {
		t.Errorf("viewer list: %d, want 403", code)
	}
	for _, body := range []string{`{"name": "", "role": "viewer"}`, `{"name": "x", "role": "owner"}`,
		`{"name": "x", "role": "viewer", "expires_at": "2020-01-01T00:00:00Z"}`} {
		if code, _ := do(t, h, users["admin"], http.MethodPost, base+"/api-tokens", body); code != http.StatusBadRequest {
			t.Errorf("create %s: %d, want 400", body, code)
		}
	}
	create := func(role string) (string, string) {
		t.Helper()
		var out struct {
			ID    string `json:"id"`
			Token string `json:"token"`
			Role  string `json:"role"`
		}
		code, body := doJSON(t, h, users["admin"], http.MethodPost, base+"/api-tokens",
			`{"name": "script", "role": "`+role+`", "expires_at": "2099-01-01T00:00:00Z"}`, &out)
		if code != http.StatusCreated || !strings.HasPrefix(out.Token, "rl_") || out.Role != role {
			t.Fatalf("create %s: %d %s", role, code, body)
		}
		return out.ID, out.Token
	}
	viewerID, viewer := create("viewer")
	_, admin := create("admin")

	var list []map[string]any
	if code, body := doJSON(t, h, users["admin"], http.MethodGet, base+"/api-tokens", ``, &list); code != http.StatusOK || len(list) != 2 {
		t.Fatalf("list: %d %s", code, body)
	}
	if _, ok := list[0]["token"]; ok {
		t.Error("list exposes token values")
	}

	// Tokens read their organization with their role.
	if code, _ := doToken(t, h, viewer, http.MethodGet, base+"/domains", ``); code != http.StatusOK {
		t.Errorf("viewer token read: %d", code)
	}
	if code, _ := doToken(t, h, viewer, http.MethodPost, base+"/domains", `{"name": "token.example"}`); code != http.StatusForbidden {
		t.Errorf("viewer token write: %d, want 403", code)
	}
	if code, body := doToken(t, h, admin, http.MethodPost, base+"/domains", `{"name": "token.example"}`); code != http.StatusCreated {
		t.Errorf("admin token write: %d %v", code, body)
	}
	if code, body := doToken(t, h, admin, http.MethodPost, base+"/approved-senders", `{"ip_range": "192.0.2.0/24"}`); code != http.StatusCreated {
		t.Errorf("admin token approval: %d %v", code, body)
	}
	if code, _ := doToken(t, h, admin, http.MethodGet, "/api/v1/orgs/"+otherOrg.String()+"/domains", ``); code != http.StatusNotFound {
		t.Errorf("other org: %d, want 404", code)
	}

	// Tokens cannot manage people, tokens or the organization.
	userID := users["viewer"].String()
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/me", ``},
		{http.MethodPost, "/api/v1/orgs", `{"name": "x"}`},
		{http.MethodPatch, base, `{"name": "x"}`},
		{http.MethodDelete, base, ``},
		{http.MethodGet, base + "/api-tokens", ``},
		{http.MethodPost, base + "/api-tokens", `{"name": "x", "role": "admin"}`},
		{http.MethodDelete, base + "/api-tokens/" + viewerID, ``},
		{http.MethodPatch, base + "/members/" + userID, `{"role": "admin"}`},
		{http.MethodDelete, base + "/members/" + userID, ``},
		{http.MethodPost, base + "/invitations", `{"email": "a@example.com", "role": "viewer"}`},
		{http.MethodPost, base + "/group-mappings", `{"group": "g", "role": "viewer"}`},
		{http.MethodPost, base + "/sources/oauth/gmail", `{}`},
		{http.MethodPatch, base + "/settings/retention", `{}`},
	} {
		if code, body := doToken(t, h, admin, c.method, c.path, c.body); code != http.StatusForbidden || body["error"].(map[string]any)["code"] != "token_forbidden" {
			t.Errorf("%s %s: %d %v, want token_forbidden", c.method, c.path, code, body)
		}
	}

	for name, token := range map[string]string{"garbage": "rl_nope_nope", "jwt-like": viewer + "x"} {
		if code, _ := doToken(t, h, token, http.MethodGet, base+"/domains", ``); code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, code)
		}
	}

	if code, _ := do(t, h, users["admin"], http.MethodDelete, base+"/api-tokens/"+uuid.NewString(), ``); code != http.StatusNotFound {
		t.Errorf("revoke unknown: %d, want 404", code)
	}
	if code, _ := do(t, h, users["admin"], http.MethodDelete, base+"/api-tokens/"+viewerID, ``); code != http.StatusNoContent {
		t.Errorf("revoke: %d", code)
	}
	if code, _ := doToken(t, h, viewer, http.MethodGet, base+"/domains", ``); code != http.StatusUnauthorized {
		t.Errorf("revoked token: %d, want 401", code)
	}
	var createdBy *string
	if err := pool.QueryRow(ctx, `SELECT created_by::text FROM approved_senders WHERE org_id = $1`, orgID).Scan(&createdBy); err != nil || createdBy != nil {
		t.Errorf("approval by token created_by = %v, %v", createdBy, err)
	}
}
