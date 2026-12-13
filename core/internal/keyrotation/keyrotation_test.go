package keyrotation

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/crypto"
	"github.com/rualens/rualens/core/internal/db"
)

// testDB creates a database of its own from RUALENS_TEST_DATABASE_URL, since
// a rotation reads every row of the tables other tests write to. Tests using
// it are skipped when the variable is not set.
func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv("RUALENS_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("RUALENS_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := db.Connect(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "rualens_keyrotation_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := db.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		admin.Exec(context.Background(), `DROP DATABASE `+name+` WITH (FORCE)`)
	})
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

// unsealed lists the bytea columns that hold no value sealed with the
// encryption key.
var unsealed = map[string]string{
	"aggregate_reports.raw":    "report as received",
	"forensic_reports.raw":     "report as received",
	"forensic_reports.sha256":  "hash",
	"tls_reports.raw":          "report as received",
	"api_tokens.secret_hash":   "hash",
	"oauth_flows.browser_hash": "hash",
	"organizations.logo":       "image",
}

// TestKinds fails when a bytea column is neither rotated nor known to hold
// no sealed value, so a new kind of sealed value cannot be missed.
func TestKinds(t *testing.T) {
	pool := testDB(t)
	rows, err := pool.Query(context.Background(), `
		SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND data_type = 'bytea'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	rotated := map[string]bool{}
	for _, k := range Kinds {
		rotated[k.Table+"."+k.Column] = true
	}
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			t.Fatal(err)
		}
		if !rotated[col] && unsealed[col] == "" {
			t.Errorf("bytea column %s is not in Kinds: add it there if it holds sealed values, or to unsealed in this test", col)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func box(t *testing.T, b byte) *crypto.Box {
	t.Helper()
	bx, err := crypto.NewBox(bytes.Repeat([]byte{b}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return bx
}

type sealedValue struct {
	kind  Kind
	key   string
	plain string
}

// seed stores a sealed value of every kind.
func seed(t *testing.T, pool *pgxpool.Pool, bx *crypto.Box) []sealedValue {
	t.Helper()
	ctx := context.Background()
	var org uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('Rotation') RETURNING id`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	insert := map[string]string{
		"sources":               `INSERT INTO sources (id, org_id, name, kind, secret) VALUES ($1::uuid, $2, 'Mailbox', 'imap', $3)`,
		"notification_channels": `INSERT INTO notification_channels (id, org_id, name, kind, secret) VALUES ($1::uuid, $2, 'Hook', 'webhook', $3)`,
		"dns_connections":       `INSERT INTO dns_connections (id, org_id, name, kind, secret) VALUES ($1::uuid, $2, 'DNS', 'cloudflare', $3)`,
		"instance_settings":     `INSERT INTO instance_settings (name, secret) SELECT $1, $3 WHERE $2::uuid IS NOT NULL`,
	}
	var out []sealedValue
	for _, k := range Kinds {
		q, ok := insert[k.Table]
		if !ok {
			t.Fatalf("no test row for %s: add one to seed", k.Table)
		}
		key := uuid.NewString()
		if k.Table == "instance_settings" {
			key = "smtp"
		}
		plain := `{"secret":"` + k.Table + `"}`
		ad, err := k.AdditionalData(key)
		if err != nil {
			t.Fatal(err)
		}
		sealed, err := bx.Seal([]byte(plain), ad)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, q, key, org, sealed); err != nil {
			t.Fatalf("%s: %v", k.Table, err)
		}
		out = append(out, sealedValue{kind: k, key: key, plain: plain})
	}
	return out
}

// opens reports whether every value opens with bx.
func opens(t *testing.T, pool *pgxpool.Pool, values []sealedValue, bx *crypto.Box) bool {
	t.Helper()
	for _, v := range values {
		var sealed []byte
		if err := pool.QueryRow(context.Background(),
			`SELECT `+v.kind.Column+` FROM `+v.kind.Table+` WHERE `+v.kind.Key+`::text = $1`, v.key).Scan(&sealed); err != nil {
			t.Fatal(err)
		}
		ad, _ := v.kind.AdditionalData(v.key)
		plain, err := bx.Open(sealed, ad)
		if err != nil {
			return false
		}
		if string(plain) != v.plain {
			t.Fatalf("%s %s = %q, want %q", v.kind.Name, v.key, plain, v.plain)
		}
	}
	return true
}

func TestRotate(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	oldBox, newBox, wrongBox := box(t, 1), box(t, 2), box(t, 3)
	values := seed(t, pool, oldBox)

	// A wrong current key changes nothing.
	if _, err := Rotate(ctx, pool, wrongBox, newBox, false); err == nil {
		t.Fatal("Rotate with a wrong current key succeeded")
	}
	if !opens(t, pool, values, oldBox) {
		t.Fatal("a failed rotation changed the values")
	}

	// A dry run checks every value and changes nothing.
	counts, err := Rotate(ctx, pool, oldBox, newBox, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range counts {
		if c.Count != 1 {
			t.Errorf("dry run counted %d %s, want 1", c.Count, c.Kind)
		}
	}
	if !opens(t, pool, values, oldBox) {
		t.Fatal("a dry run changed the values")
	}

	counts, err = Rotate(ctx, pool, oldBox, newBox, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(counts) != len(Kinds) {
		t.Fatalf("counts = %v, want one per kind", counts)
	}
	if !opens(t, pool, values, newBox) {
		t.Fatal("a value does not open with the new key")
	}
	for _, v := range values {
		if opens(t, pool, []sealedValue{v}, oldBox) {
			t.Errorf("%s still opens with the old key", v.kind.Name)
		}
	}
}
