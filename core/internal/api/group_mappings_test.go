package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
)

func TestGroupMappings(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String()
	owner, admin, viewer := users["owner"], users["admin"], users["viewer"]

	// A user whose last sign-in reported the secops group.
	var memberID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (issuer, subject, email, groups) VALUES ('test', $1, 'm@example.com', '{secops}')
		RETURNING id`, uuid.NewString()).Scan(&memberID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, memberID) })
	memberRole := func() string {
		t.Helper()
		var members struct {
			Members []member `json:"members"`
		}
		if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/members", ``, &members); code != http.StatusOK {
			t.Fatalf("members: %d %s", code, body)
		}
		for _, m := range members.Members {
			if m.UserID == memberID {
				return m.Role + "/" + m.Source
			}
		}
		return ""
	}

	if code, _ := do(t, h, admin, http.MethodPost, base+"/group-mappings", `{"group":"secops","role":"admin"}`); code != http.StatusForbidden {
		t.Errorf("admin create: %d, want 403", code)
	}
	if code, _ := do(t, h, owner, http.MethodPost, base+"/group-mappings", `{"group":" ","role":"admin"}`); code != http.StatusBadRequest {
		t.Errorf("empty group: %d, want 400", code)
	}
	code, m := do(t, h, owner, http.MethodPost, base+"/group-mappings", `{"group":"secops","role":"admin"}`)
	if code != http.StatusCreated || m["group"] != "secops" {
		t.Fatalf("create: %d %v", code, m)
	}
	if code, _ := do(t, h, owner, http.MethodPost, base+"/group-mappings", `{"group":"secops","role":"viewer"}`); code != http.StatusConflict {
		t.Errorf("duplicate: %d, want 409", code)
	}
	// The mapping applies at once to users whose groups are known.
	if got := memberRole(); got != "admin/idp" {
		t.Errorf("after create: %q", got)
	}

	var list []groupMapping
	if code, body := doJSON(t, h, viewer, http.MethodGet, base+"/group-mappings", ``, &list); code != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: %d %s %v", code, body, list)
	}
	item := base + "/group-mappings/" + m["id"].(string)
	if code, _ := do(t, h, owner, http.MethodPatch, item, `{"role":"viewer"}`); code != http.StatusOK {
		t.Errorf("update: %d", code)
	}
	if got := memberRole(); got != "viewer/idp" {
		t.Errorf("after update: %q", got)
	}

	// Memberships from mappings cannot be changed by hand.
	path := base + "/members/" + memberID.String()
	if code, _ := do(t, h, owner, http.MethodPatch, path, `{"role":"admin"}`); code != http.StatusConflict {
		t.Errorf("edit managed membership: %d, want 409", code)
	}
	if code, _ := do(t, h, admin, http.MethodDelete, path, ``); code != http.StatusConflict {
		t.Errorf("remove managed membership: %d, want 409", code)
	}
	if got := memberRole(); got != "viewer/idp" {
		t.Errorf("after rejected edits: %q", got)
	}

	if code, _ := do(t, h, owner, http.MethodDelete, item, ``); code != http.StatusNoContent {
		t.Errorf("delete: %d", code)
	}
	if got := memberRole(); got != "" {
		t.Errorf("after delete: %q", got)
	}
	if code, _ := do(t, h, owner, http.MethodDelete, item, ``); code != http.StatusNotFound {
		t.Errorf("delete again: %d, want 404", code)
	}
}
