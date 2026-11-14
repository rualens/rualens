package tokens

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/db"
)

func TestGenerate(t *testing.T) {
	value, prefix, hash := generate()
	if !IsToken(value) || !strings.HasPrefix(value, Scheme+prefix+"_") || len(prefix) != 13 || len(hash) != 32 {
		t.Errorf("generate() = %q, %q, %x", value, prefix, hash)
	}
	if other, _, _ := generate(); other == value {
		t.Error("generate returned the same token twice")
	}
	if IsToken("eyJhbGciOi.payload.sig") {
		t.Error("a JWT is not a token")
	}
}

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

func TestTokens(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	var orgID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('tokens') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users (issuer, subject, email) VALUES ('test', $1, 'tokens@example.com') RETURNING id`,
		uuid.NewString()).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID)
		pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})

	tok, value, err := Create(ctx, pool, orgID, userID, "ci", RoleViewer, nil)
	if err != nil {
		t.Fatal(err)
	}
	if tok.CreatedByEmail != "tokens@example.com" || tok.Prefix == "" || !strings.Contains(value, tok.Prefix) {
		t.Errorf("Create = %+v, %q", tok, value)
	}
	var stored []byte
	if err := pool.QueryRow(ctx, `SELECT secret_hash FROM api_tokens WHERE id = $1`, tok.ID).Scan(&stored); err != nil ||
		strings.Contains(string(stored), value) {
		t.Errorf("stored secret: %v", err)
	}

	got, err := Authenticate(ctx, pool, value)
	if err != nil || got.ID != tok.ID || got.OrgID != orgID || got.Role != RoleViewer {
		t.Fatalf("Authenticate = %+v, %v", got, err)
	}
	var used *time.Time
	if err := pool.QueryRow(ctx, `SELECT last_used_at FROM api_tokens WHERE id = $1`, tok.ID).Scan(&used); err != nil || used == nil {
		t.Fatalf("last_used_at = %v, %v", used, err)
	}
	// A second use within a minute does not write again.
	if _, err := pool.Exec(ctx, `UPDATE api_tokens SET last_used_at = now() - interval '30 seconds' WHERE id = $1`, tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Authenticate(ctx, pool, value); err != nil {
		t.Fatal(err)
	}
	var recent bool
	if err := pool.QueryRow(ctx, `SELECT last_used_at < now() - interval '20 seconds' FROM api_tokens WHERE id = $1`, tok.ID).Scan(&recent); err != nil || !recent {
		t.Errorf("last_used_at rewritten within a minute: %v", err)
	}

	prefixOnly := value[:strings.LastIndexByte(value, '_')+1]
	for name, v := range map[string]string{
		"wrong secret":   prefixOnly + "AAAA",
		"unknown prefix": Scheme + "aaaaaaaaaaaaa_secret",
		"no prefix":      Scheme + "_secret",
		"no scheme":      strings.TrimPrefix(value, Scheme),
		"empty":          "",
	} {
		if _, err := Authenticate(ctx, pool, v); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}

	past := time.Now().Add(-time.Hour)
	expired, expiredValue, err := Create(ctx, pool, orgID, userID, "old", RoleAdmin, &past)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Authenticate(ctx, pool, expiredValue); !errors.Is(err, ErrInvalid) {
		t.Errorf("expired token: %v", err)
	}
	list, err := List(ctx, pool, orgID)
	if err != nil || len(list) != 2 || list[0].ID != expired.ID {
		t.Errorf("List = %+v, %v", list, err)
	}

	if err := Revoke(ctx, pool, uuid.New(), tok.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Revoke from another org = %v", err)
	}
	if err := Revoke(ctx, pool, orgID, tok.ID); err != nil {
		t.Fatal(err)
	}
	if err := Revoke(ctx, pool, orgID, tok.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Revoke = %v", err)
	}
	if _, err := Authenticate(ctx, pool, value); !errors.Is(err, ErrInvalid) {
		t.Errorf("revoked token: %v", err)
	}
	if list, _ := List(ctx, pool, orgID); len(list) != 1 {
		t.Errorf("List after revoke = %+v", list)
	}
}
