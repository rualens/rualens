package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
)

func TestInstanceStatus(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	var failing uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO sources (org_id, name, kind, last_status, last_error, last_run_at)
		VALUES ($1, 'Broken mailbox', 'imap', 'error', 'login failed', now()) RETURNING id`, orgID).Scan(&failing); err != nil {
		t.Fatal(err)
	}
	adminEmail := "status-" + uuid.NewString()[:8] + "@example.com"
	admin := testUser(t, pool, adminEmail)
	h := testServer(t, pool, &config.Config{AdminEmail: adminEmail})
	const path = "/api/v1/instance/status"

	if code, _ := do(t, h, users["owner"], http.MethodGet, path, ``); code != http.StatusForbidden {
		t.Errorf("organization owner: %d, want 403", code)
	}
	code, body := doAs(t, h, admin, adminEmail, http.MethodGet, path, ``)
	if code != http.StatusOK {
		t.Fatalf("status: %d %s", code, body)
	}
	var out struct {
		Version string `json:"version"`
		Schema  struct {
			Current int64 `json:"current"`
			Latest  int64 `json:"latest"`
		} `json:"schema"`
		Roles   map[string]bool `json:"roles"`
		Sources []statusSource  `json:"sources"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if out.Version == "" || out.Schema.Latest == 0 || out.Schema.Current != out.Schema.Latest || !out.Roles["api"] {
		t.Errorf("status = %+v", out)
	}
	found := false
	for _, s := range out.Sources {
		if s.ID == failing {
			found = s.OrgName == "test" && s.LastError == "login failed" && s.LastStatus == "error"
		}
		if s.LastStatus != "error" && !s.NeedsReconnect && !found {
			t.Errorf("source %s listed before the failing one", s.ID)
			break
		}
	}
	if !found {
		t.Errorf("failing source missing or wrong in %s", body)
	}
}
