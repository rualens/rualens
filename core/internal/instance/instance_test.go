package instance

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/crypto"
	"github.com/rualens/rualens/core/internal/db"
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

// testGroup returns a group with a unique name, a lock variable and a
// field of each kind.
func testGroup(t *testing.T, pool *pgxpool.Pool) Group {
	t.Helper()
	name := "test-" + uuid.NewString()[:8]
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM instance_settings WHERE name = $1`, name) })
	env := "RUALENS_TEST_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
	return Group{
		Name: name,
		Lock: []string{env + "_HOST"},
		Fields: []Field{
			{Name: "host", Env: env + "_HOST"},
			{Name: "port", Env: env + "_PORT", Kind: Int, Default: 587},
			{Name: "tls", Env: env + "_TLS", Kind: Bool},
			{Name: "password", Env: env + "_PASSWORD", Secret: true},
		},
		Validate: func(v Values) error {
			if v.Int("port") < 1 || v.Int("port") > 65535 {
				return Invalid("port must be between 1 and 65535")
			}
			return nil
		},
	}
}

func testStore(t *testing.T, pool *pgxpool.Pool, groups ...Group) *Store {
	t.Helper()
	box, err := crypto.NewBox(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(pool, box, groups...)
}

func TestStore(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	g := testGroup(t, pool)
	s := testStore(t, pool, g)
	var user *uuid.UUID

	// Nothing stored: defaults.
	st, err := s.Get(ctx, g.Name)
	if err != nil || st.Locked || st.Stored || st.Values.Int("port") != 587 || st.Values.String("host") != "" || st.Values.Bool("tls") {
		t.Fatalf("defaults = %+v, %v", st, err)
	}

	// Saving validates the merged values and keeps what is left out.
	if _, err := s.Save(ctx, g.Name, Update{Values: map[string]any{"port": float64(0)}}, user); err == nil {
		t.Error("invalid port saved")
	} else if ve := (*ValidationError)(nil); !errors.As(err, &ve) {
		t.Errorf("invalid port error = %v, want a ValidationError", err)
	}
	if _, err := s.Save(ctx, g.Name, Update{Values: map[string]any{"nope": "x"}}, user); err == nil {
		t.Error("unknown field saved")
	}
	if _, err := s.Save(ctx, g.Name, Update{Values: map[string]any{"password": "x"}}, user); err == nil {
		t.Error("secret saved as a plain value")
	}
	st, err = s.Save(ctx, g.Name, Update{
		Values:  map[string]any{"host": "smtp.example.com", "tls": true},
		Secrets: map[string]string{"password": "hunter2"},
	}, user)
	if err != nil || !st.Stored || st.Values.String("host") != "smtp.example.com" || st.Values.Int("port") != 587 ||
		!st.Values.Bool("tls") || st.Values.String("password") != "hunter2" {
		t.Fatalf("saved = %+v, %v", st, err)
	}
	st, err = s.Save(ctx, g.Name, Update{Values: map[string]any{"port": float64(2525)}}, user)
	if err != nil || st.Values.String("host") != "smtp.example.com" || st.Values.Int("port") != 2525 ||
		st.Values.String("password") != "hunter2" {
		t.Fatalf("partial update = %+v, %v", st, err)
	}

	// The secret is sealed in the database, and another store reads it.
	var plain, sealed []byte
	if err := pool.QueryRow(ctx, `SELECT value, secret FROM instance_settings WHERE name = $1`, g.Name).Scan(&plain, &sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(plain, []byte("hunter2")) || bytes.Contains(sealed, []byte("hunter2")) {
		t.Error("the secret is stored in clear")
	}
	if st, err := testStore(t, pool, g).Get(ctx, g.Name); err != nil || st.Values.String("password") != "hunter2" {
		t.Errorf("other store = %+v, %v", st, err)
	}

	// An empty secret clears it.
	if st, err := s.Save(ctx, g.Name, Update{Secrets: map[string]string{"password": ""}}, user); err != nil ||
		st.Values.String("password") != "" {
		t.Errorf("cleared secret = %+v, %v", st, err)
	}

	// With the lock variable set, the environment wins and saving is refused.
	t.Setenv(g.Lock[0], "env.example.com")
	t.Setenv(g.Fields[1].Env, "465")
	s = testStore(t, pool, g)
	st, err = s.Get(ctx, g.Name)
	if err != nil || !st.Locked || st.Values.String("host") != "env.example.com" || st.Values.Int("port") != 465 ||
		st.Values.Bool("tls") {
		t.Errorf("locked = %+v, %v", st, err)
	}
	if _, err := s.Save(ctx, g.Name, Update{Values: map[string]any{"host": "x"}}, user); !errors.Is(err, ErrLocked) {
		t.Errorf("save locked: %v, want ErrLocked", err)
	}
	if _, err := s.Reset(ctx, g.Name); !errors.Is(err, ErrLocked) {
		t.Errorf("reset locked: %v, want ErrLocked", err)
	}
	t.Setenv(g.Fields[1].Env, "many")
	if _, err := testStore(t, pool, g).Get(ctx, g.Name); err == nil {
		t.Error("invalid environment value accepted")
	}

	// Reset goes back to the defaults.
	t.Setenv(g.Lock[0], "")
	t.Setenv(g.Fields[1].Env, "")
	s = testStore(t, pool, g)
	if had, err := s.Reset(ctx, g.Name); err != nil || !had {
		t.Fatalf("reset = %v, %v", had, err)
	}
	if st, err := s.Get(ctx, g.Name); err != nil || st.Stored || st.Values.String("host") != "" {
		t.Errorf("after reset = %+v, %v", st, err)
	}
	if _, err := s.Get(ctx, "nope"); !errors.Is(err, ErrUnknownGroup) {
		t.Errorf("unknown group: %v", err)
	}
}

func TestSMTPConfig(t *testing.T) {
	for _, c := range []struct {
		name string
		v    Values
		want string // host:port, or the error
	}{
		{"off", Values{}, ":0"},
		{"default port", Values{"host": "smtp.example.com", "tls": "TLS", "from": "a@example.com"}, "smtp.example.com:465"},
		{"port", Values{"host": "smtp.example.com", "tls": "starttls", "port": 2525, "from": "a@example.com"}, "smtp.example.com:2525"},
		{"bad tls", Values{"host": "smtp.example.com", "tls": "ssl", "from": "a@example.com"}, "tls must be"},
		{"bad port", Values{"host": "smtp.example.com", "tls": "none", "port": 70000, "from": "a@example.com"}, "port must be"},
		{"no from", Values{"host": "smtp.example.com", "tls": "none"}, "from must be"},
	} {
		got, err := smtpConfig(c.v)
		s := got.Host + ":" + strconv.Itoa(got.Port)
		if err != nil {
			s = err.Error()
		}
		if !strings.HasPrefix(s, c.want) {
			t.Errorf("%s: %q, want %q", c.name, s, c.want)
		}
	}
}

func TestOAuthGroups(t *testing.T) {
	for _, c := range []struct {
		name string
		g    Group
		v    Values
		want string // empty when valid
	}{
		{"google off", Google, Values{}, ""},
		{"google", Google, Values{"client_id": "id", "client_secret": "s"}, ""},
		{"google no secret", Google, Values{"client_id": "id"}, "client_secret is required"},
		{"microsoft", Microsoft, Values{"client_id": "id", "client_secret": "s", "tenant": "common"}, ""},
		{"microsoft no tenant", Microsoft, Values{"client_id": "id", "client_secret": "s", "tenant": " "}, "tenant is required"},
	} {
		err := c.g.Validate(c.v)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

// TestGeneralGroups checks the groups that replaced configuration
// variables: their defaults, and how their variables are read.
func TestGeneralGroups(t *testing.T) {
	ctx := context.Background()
	// Without a database only locked groups load, so only the environment
	// is tested here.
	for raw, want := range map[string]string{"true": OrgCreationEveryone, "FALSE": OrgCreationNobody, "admins": OrgCreationAdmins, "1": OrgCreationEveryone} {
		t.Setenv("RUALENS_ALLOW_ORG_CREATION", raw)
		st := NewStore(nil, nil, Groups()...)
		if got, err := st.OrgCreation(ctx); err != nil || got != want {
			t.Errorf("RUALENS_ALLOW_ORG_CREATION=%s: %q, %v, want %q", raw, got, err, want)
		}
	}
	t.Setenv("RUALENS_ALLOW_ORG_CREATION", "maybe")
	if err := NewStore(nil, nil, Groups()...).CheckEnv(); err == nil {
		t.Error("RUALENS_ALLOW_ORG_CREATION=maybe accepted")
	}
	t.Setenv("RUALENS_ALLOW_ORG_CREATION", "")

	t.Setenv("RUALENS_DEFAULT_LOCALE", "IT")
	if got, err := NewStore(nil, nil, Groups()...).DefaultLocale(ctx); err != nil || got != "it" {
		t.Errorf("RUALENS_DEFAULT_LOCALE=IT: %q, %v", got, err)
	}
	t.Setenv("RUALENS_DEFAULT_LOCALE", "xx")
	if err := NewStore(nil, nil, Groups()...).CheckEnv(); err == nil {
		t.Error("RUALENS_DEFAULT_LOCALE=xx accepted")
	}
	t.Setenv("RUALENS_DEFAULT_LOCALE", "")

	// One variable locks the group; the others keep their default, and 0
	// keeps data forever.
	t.Setenv("RUALENS_RETENTION_AGGREGATE_DAYS", "730")
	t.Setenv("RUALENS_RETENTION_RAW_DAYS", "0")
	ret, err := NewStore(nil, nil, Groups()...).RetentionDefaults(ctx)
	if err != nil || ret.AggregateDays == nil || *ret.AggregateDays != 730 || ret.RawDays != nil ||
		ret.ForensicDays == nil || *ret.ForensicDays != 365 || ret.AuditDays == nil || *ret.AuditDays != 365 {
		t.Errorf("retention = %+v, %v", ret, err)
	}
	for _, v := range []string{"10", "forever"} {
		t.Setenv("RUALENS_RETENTION_STATS_DAYS", v)
		if err := NewStore(nil, nil, Groups()...).CheckEnv(); err == nil {
			t.Errorf("RUALENS_RETENTION_STATS_DAYS=%s accepted", v)
		}
	}

	t.Setenv("RUALENS_MAX_UPLOAD_MB", "50")
	if n, err := NewStore(nil, nil, Groups()...).MaxUploadBytes(ctx); err != nil || n != 50<<20 {
		t.Errorf("RUALENS_MAX_UPLOAD_MB=50: %d, %v", n, err)
	}
}
