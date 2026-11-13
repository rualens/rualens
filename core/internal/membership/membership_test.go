package membership

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/db"
)

func TestGroups(t *testing.T) {
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	tests := []struct {
		name   string
		claim  string
		sets   []json.RawMessage
		want   []string
		wantOK bool
	}{
		{"list", "groups", []json.RawMessage{raw(`{"groups":["a","b",""]}`)}, []string{"a", "b"}, true},
		{"absent", "groups", []json.RawMessage{raw(`{"sub":"x"}`)}, []string{}, true},
		{"null", "groups", []json.RawMessage{raw(`{"groups":null}`)}, []string{}, true},
		{"string", "groups", []json.RawMessage{raw(`{"groups":"admins"}`)}, []string{"admins"}, true},
		{"nested", "realm_access.roles", []json.RawMessage{raw(`{"realm_access":{"roles":["r1"]}}`)}, []string{"r1"}, true},
		{"zitadel roles", "urn:zitadel:iam:org:project:roles",
			[]json.RawMessage{raw(`{"urn:zitadel:iam:org:project:roles":{"owner":{"1":"x"},"admin":{"1":"x"}}}`)},
			[]string{"admin", "owner"}, true},
		{"dotted name", "https://example.com/groups", []json.RawMessage{raw(`{"https://example.com/groups":["g"]}`)}, []string{"g"}, true},
		{"userinfo wins", "groups", []json.RawMessage{raw(`{"groups":["token"]}`), raw(`{"groups":["info"]}`)}, []string{"info"}, true},
		{"token when userinfo lacks it", "groups", []json.RawMessage{raw(`{"groups":["token"]}`), raw(`{"sub":"x"}`)}, []string{"token"}, true},
		{"entra overage", "groups", []json.RawMessage{raw(`{"_claim_names":{"groups":"src1"},"_claim_sources":{}}`)}, nil, false},
		{"wrong type", "groups", []json.RawMessage{raw(`{"groups":42}`)}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Groups(tt.claim, tt.sets...)
			if ok != tt.wantOK || !slices.Equal(got, tt.want) {
				t.Errorf("Groups = %v, %v; want %v, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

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

type fixture struct {
	t    *testing.T
	pool *pgxpool.Pool
}

func (f fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) org() uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO organizations (name) VALUES ('test') RETURNING id`).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { f.pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, id) })
	return id
}

func (f fixture) user() uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO users (issuer, subject) VALUES ('test', $1) RETURNING id`,
		uuid.NewString()).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { f.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, id) })
	return id
}

func (f fixture) mapping(org uuid.UUID, group, role string) {
	f.t.Helper()
	f.exec(`INSERT INTO group_role_mappings (org_id, group_name, role) VALUES ($1, $2, $3)
		ON CONFLICT (org_id, group_name) DO UPDATE SET role = EXCLUDED.role`, org, group, role)
}

// membership returns "role/source", or "" when there is none.
func (f fixture) membership(org, user uuid.UUID) string {
	f.t.Helper()
	var role, source string
	err := f.pool.QueryRow(context.Background(), `SELECT role, source FROM memberships WHERE org_id = $1 AND user_id = $2`,
		org, user).Scan(&role, &source)
	if err == pgx.ErrNoRows {
		return ""
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return role + "/" + source
}

func (f fixture) syncUser(user uuid.UUID, groups ...string) {
	f.t.Helper()
	err := pgx.BeginFunc(context.Background(), f.pool, func(tx pgx.Tx) error {
		return SyncUser(context.Background(), tx, user, groups)
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) syncOrg(org uuid.UUID) {
	f.t.Helper()
	err := pgx.BeginFunc(context.Background(), f.pool, func(tx pgx.Tx) error {
		return SyncOrg(context.Background(), tx, org)
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func TestSyncUser(t *testing.T) {
	f := fixture{t, testDB(t)}
	org, other := f.org(), f.org()
	f.mapping(org, "staff", "viewer")
	f.mapping(org, "secops", "admin")
	f.mapping(other, "staff", "admin")
	u := f.user()
	// Someone else owns the organizations, so the user can be demoted.
	owner := f.user()
	f.exec(`INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $3, 'owner'), ($2, $3, 'owner')`, org, other, owner)

	// Created in every organization mapping one of the groups.
	f.syncUser(u, "staff")
	if got := f.membership(org, u); got != "viewer/idp" {
		t.Errorf("org: %q", got)
	}
	if got := f.membership(other, u); got != "admin/idp" {
		t.Errorf("other: %q", got)
	}

	// The highest mapped role wins.
	f.syncUser(u, "staff", "secops")
	if got := f.membership(org, u); got != "admin/idp" {
		t.Errorf("highest role: %q", got)
	}

	// Updated when a group is left, removed when none is mapped any more.
	f.syncUser(u, "secops")
	if got := f.membership(org, u); got != "admin/idp" {
		t.Errorf("org after leaving staff: %q", got)
	}
	if got := f.membership(other, u); got != "" {
		t.Errorf("other after leaving staff: %q", got)
	}
	f.syncUser(u)
	if got := f.membership(org, u); got != "" {
		t.Errorf("org without groups: %q", got)
	}

	// Manual memberships are never changed.
	f.exec(`INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $2, 'viewer')`, org, u)
	f.syncUser(u, "secops")
	if got := f.membership(org, u); got != "viewer/manual" {
		t.Errorf("manual after sync: %q", got)
	}
	f.syncUser(u)
	if got := f.membership(org, u); got != "viewer/manual" {
		t.Errorf("manual without groups: %q", got)
	}
}

func TestSyncKeepsLastOwner(t *testing.T) {
	f := fixture{t, testDB(t)}
	org := f.org()
	f.mapping(org, "owners", "owner")
	a, b := f.user(), f.user()
	f.syncUser(a, "owners")
	f.syncUser(b, "owners")

	// Demoting one owner is fine while another one remains.
	f.syncUser(a)
	if got := f.membership(org, a); got != "" {
		t.Errorf("a: %q", got)
	}
	// The last owner is neither removed nor demoted.
	f.mapping(org, "owners", "viewer")
	f.syncOrg(org)
	if got := f.membership(org, b); got != "owner/idp" {
		t.Errorf("last owner demoted: %q", got)
	}
	f.syncUser(b)
	if got := f.membership(org, b); got != "owner/idp" {
		t.Errorf("last owner removed: %q", got)
	}
	// Once someone else owns the organization, the sync catches up.
	f.exec(`INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $2, 'owner')`, org, a)
	f.syncUser(b)
	if got := f.membership(org, b); got != "" {
		t.Errorf("b after a new owner: %q", got)
	}
}

func TestSyncOrg(t *testing.T) {
	f := fixture{t, testDB(t)}
	org := f.org()
	owner := f.user()
	f.exec(`INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $2, 'owner')`, org, owner)
	u, unknown := f.user(), f.user()
	f.syncUser(u, "staff")

	// New mappings apply to users whose groups are known.
	f.mapping(org, "staff", "admin")
	f.syncOrg(org)
	if got := f.membership(org, u); got != "admin/idp" {
		t.Errorf("after mapping: %q", got)
	}
	if got := f.membership(org, unknown); got != "" {
		t.Errorf("user without known groups: %q", got)
	}
	f.exec(`DELETE FROM group_role_mappings WHERE org_id = $1`, org)
	f.syncOrg(org)
	if got := f.membership(org, u); got != "" {
		t.Errorf("after deleting the mapping: %q", got)
	}
	if got := f.membership(org, owner); got != "owner/manual" {
		t.Errorf("manual owner: %q", got)
	}
}
