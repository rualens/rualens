package auth

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestMoveToIssuer(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	oldIss, newIss, otherIss := "http://"+uuid.NewString(), "https://"+uuid.NewString(), "https://"+uuid.NewString()
	sub, unrelated := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM users WHERE issuer = ANY ($1)`, []string{oldIss, newIss, otherIss})
	})
	user := func(issuer, subject string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (issuer, subject, email) VALUES ($1, $2, 'a@example.com') RETURNING id`,
			issuer, subject).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	org := func() uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('o') RETURNING id`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, id) })
		return id
	}
	member := func(o, u uuid.UUID, role string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO memberships (org_id, user_id, role) VALUES ($1, $2, $3)`, o, u, role); err != nil {
			t.Fatal(err)
		}
	}

	// The original user, a duplicate created under the new issuer and a user
	// of another provider.
	orig := user(oldIss, sub)
	dup := user(newIss, sub)
	other := user(otherIss, unrelated)
	shared, created := org(), org()
	member(shared, orig, "owner")
	member(shared, dup, "viewer")
	member(created, dup, "owner")

	known, err := UsersOfOtherIssuers(ctx, pool, newIss)
	if err != nil {
		t.Fatal(err)
	}
	if known[sub] != "a@example.com" || known[unrelated] == "" {
		t.Errorf("known = %v", known)
	}

	if err := MoveToIssuer(ctx, pool, newIss, []string{sub}); err != nil {
		t.Fatal(err)
	}
	var issuer string
	if err := pool.QueryRow(ctx, `SELECT issuer FROM users WHERE id = $1`, orig).Scan(&issuer); err != nil || issuer != newIss {
		t.Fatalf("original user: issuer %q, %v", issuer, err)
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE id = $1`, dup).Scan(&n)
	if n != 0 {
		t.Error("duplicate user kept")
	}
	roles := map[uuid.UUID]string{}
	rows, _ := pool.Query(ctx, `SELECT org_id, role FROM memberships WHERE user_id = $1`, orig)
	for rows.Next() {
		var o uuid.UUID
		var r string
		rows.Scan(&o, &r)
		roles[o] = r
	}
	if roles[shared] != "owner" || roles[created] != "owner" || len(roles) != 2 {
		t.Errorf("memberships = %v", roles)
	}
	if err := pool.QueryRow(ctx, `SELECT issuer FROM users WHERE id = $1`, other).Scan(&issuer); err != nil || issuer != otherIss {
		t.Errorf("unrelated user: issuer %q, %v", issuer, err)
	}
}
