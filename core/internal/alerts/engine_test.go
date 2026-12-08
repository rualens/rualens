package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/notify"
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

// fakeEvaluator fires the subjects in firing, or fails with err.
type fakeEvaluator struct {
	mu     sync.Mutex
	firing []Firing
	err    error
}

func (f *fakeEvaluator) Type() string                   { return "fake" }
func (f *fakeEvaluator) DefaultParams() json.RawMessage { return json.RawMessage(`{"threshold":10}`) }
func (f *fakeEvaluator) ValidateParams(p json.RawMessage) (json.RawMessage, error) {
	return p, nil
}

func (f *fakeEvaluator) Evaluate(context.Context, *pgxpool.Pool, uuid.UUID, json.RawMessage) ([]Firing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.firing, f.err
}

func (f *fakeEvaluator) set(err error, subjects ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
	f.firing = nil
	for _, s := range subjects {
		f.firing = append(f.firing, Firing{Subject: s, Summary: "Subject " + s, Details: map[string]string{"subject": s}})
	}
}

type sent struct {
	channel uuid.UUID // uuid.Nil for email
	event   string
	subject string
}

// fakeNotifier records queued notifications.
type fakeNotifier struct {
	mu   sync.Mutex
	sent []sent
	err  error
}

func (n *fakeNotifier) EnqueueEmail(context.Context, notify.Message) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.err != nil {
		return n.err
	}
	n.sent = append(n.sent, sent{event: "email"})
	return nil
}

func (n *fakeNotifier) EnqueueWebhook(_ context.Context, channelID uuid.UUID, eventType string, body []byte) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.err != nil {
		return n.err
	}
	var ev struct {
		Data struct {
			Alert Alert `json:"alert"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		return err
	}
	n.sent = append(n.sent, sent{channel: channelID, event: eventType, subject: ev.Data.Alert.Subject})
	return nil
}

// take returns and clears the recorded notifications.
func (n *fakeNotifier) take() []sent {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := n.sent
	n.sent = nil
	return s
}

type engineFixture struct {
	pool     *pgxpool.Pool
	orgID    uuid.UUID
	webhook  uuid.UUID
	ev       *fakeEvaluator
	notifier *fakeNotifier
	engine   *Engine
}

func newFixture(t *testing.T) *engineFixture {
	t.Helper()
	pool := testDB(t)
	ctx := context.Background()
	f := &engineFixture{pool: pool, ev: &fakeEvaluator{}, notifier: &fakeNotifier{}}
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('Acme') RETURNING id`).Scan(&f.orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, f.orgID) })
	reg := NewRegistry(f.ev)
	f.engine = NewEngine(pool, reg, f.notifier, "https://dmarc.example.com", func() string { return "en" })

	f.webhook = uuid.New()
	emailID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO notification_channels (id, org_id, name, kind, config) VALUES
			($1, $3, 'Hook', 'webhook', '{"url":"https://hooks.example.com"}'),
			($2, $3, 'Ops', 'email', '{"recipients":["ops@example.com"]}')`,
		f.webhook, emailID, f.orgID); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	for _, ch := range []uuid.UUID{f.webhook, emailID} {
		if err := reg.EnableDefaults(ctx, tx, f.orgID, ch); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *engineFixture) evaluate(t *testing.T) {
	t.Helper()
	if err := f.engine.Evaluate(context.Background(), f.orgID); err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
}

// open returns the open alerts by subject.
func (f *engineFixture) open(t *testing.T) map[string]uuid.UUID {
	t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT subject, id FROM alerts WHERE org_id = $1 AND state = 'open'`, f.orgID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]uuid.UUID{}
	for rows.Next() {
		var s string
		var id uuid.UUID
		if err := rows.Scan(&s, &id); err != nil {
			t.Fatal(err)
		}
		out[s] = id
	}
	return out
}

// notifications returns the notifications recorded for an alert, with the
// channels sorted by name.
func (f *engineFixture) notifications(t *testing.T, id uuid.UUID) []Notification {
	t.Helper()
	var n []Notification
	if err := f.pool.QueryRow(context.Background(), `SELECT notifications FROM alerts WHERE id = $1`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	for _, x := range n {
		slices.Sort(x.Channels)
	}
	return n
}

// count tallies notifications by event and subject.
func count(s []sent) map[string]int {
	out := map[string]int{}
	for _, x := range s {
		key := x.event
		if x.subject != "" {
			key += " " + x.subject
		}
		out[key]++
	}
	return out
}

func TestEngineTransitions(t *testing.T) {
	f := newFixture(t)

	// Two subjects fire: two alerts open, each notified to both channels.
	f.ev.set(nil, "a", "b", "a")
	f.evaluate(t)
	open := f.open(t)
	if len(open) != 2 {
		t.Fatalf("open = %v, want a and b", open)
	}
	got := count(f.notifier.take())
	if got["alert.opened a"] != 1 || got["alert.opened b"] != 1 || got["email"] != 2 || len(got) != 3 {
		t.Errorf("notifications = %v", got)
	}
	// The notification is recorded with the channels it went to.
	if n := f.notifications(t, open["a"]); len(n) != 1 || n[0].State != StateOpen || n[0].At.IsZero() ||
		strings.Join(n[0].Channels, ",") != "Hook,Ops" {
		t.Errorf("recorded notifications = %+v", n)
	}

	// Still firing: nothing changes and nothing is sent again.
	f.evaluate(t)
	if again := f.open(t); again["a"] != open["a"] || again["b"] != open["b"] {
		t.Errorf("open alerts changed: %v -> %v", open, again)
	}
	if s := f.notifier.take(); len(s) != 0 {
		t.Errorf("repeated notifications: %v", s)
	}

	// a stops firing: it resolves.
	f.ev.set(nil, "b")
	f.evaluate(t)
	if open := f.open(t); len(open) != 1 || open["b"] == uuid.Nil {
		t.Errorf("open = %v, want b", open)
	}
	got = count(f.notifier.take())
	if got["alert.resolved a"] != 1 || got["email"] != 1 || len(got) != 2 {
		t.Errorf("notifications = %v", got)
	}
	if n := f.notifications(t, open["a"]); len(n) != 2 || n[1].State != StateResolved || n[1].At.Before(n[0].At) {
		t.Errorf("recorded notifications = %+v", n)
	}
	var resolvedAt *string
	if err := f.pool.QueryRow(context.Background(),
		`SELECT resolved_at::text FROM alerts WHERE id = $1 AND state = 'resolved'`, open["a"]).Scan(&resolvedAt); err != nil || resolvedAt == nil {
		t.Errorf("a not resolved: %v %v", resolvedAt, err)
	}

	// a fires again: a new alert opens.
	f.ev.set(nil, "a", "b")
	f.evaluate(t)
	if reopened := f.open(t); reopened["a"] == uuid.Nil || reopened["a"] == open["a"] {
		t.Errorf("a not reopened as a new alert: %v", reopened)
	}
	if got := count(f.notifier.take()); got["alert.opened a"] != 1 || len(got) != 2 {
		t.Errorf("notifications = %v", got)
	}

	// A failing evaluator leaves open alerts alone.
	f.ev.set(errors.New("boom"))
	if err := f.engine.Evaluate(context.Background(), f.orgID); err == nil {
		t.Error("Evaluate succeeded with a failing evaluator")
	}
	if open := f.open(t); len(open) != 2 {
		t.Errorf("open = %v after evaluator error", open)
	}

	// Disabling the rule resolves its alerts without notifications.
	if _, err := f.pool.Exec(context.Background(), `UPDATE alert_rules SET enabled = false WHERE org_id = $1`, f.orgID); err != nil {
		t.Fatal(err)
	}
	f.evaluate(t)
	if open := f.open(t); len(open) != 0 {
		t.Errorf("open = %v with the rule disabled", open)
	}
	if s := f.notifier.take(); len(s) != 0 {
		t.Errorf("notifications for a disabled rule: %v", s)
	}
}

func TestEngineNotificationRetry(t *testing.T) {
	f := newFixture(t)

	// Queuing fails: the alert opens and its notification stays pending.
	f.notifier.err = errors.New("queue down")
	f.ev.set(nil, "a")
	if err := f.engine.Evaluate(context.Background(), f.orgID); err == nil {
		t.Error("Evaluate succeeded while notifications failed")
	}
	if len(f.open(t)) != 1 {
		t.Fatal("alert not opened")
	}

	// The next run sends it, once.
	f.notifier.err = nil
	f.evaluate(t)
	if got := count(f.notifier.take()); got["alert.opened a"] != 1 || got["email"] != 1 {
		t.Errorf("notifications = %v", got)
	}
	f.evaluate(t)
	if s := f.notifier.take(); len(s) != 0 {
		t.Errorf("notification sent twice: %v", s)
	}

	// An alert that opens and resolves before any notification goes out
	// sends nothing.
	f.notifier.err = errors.New("queue down")
	f.ev.set(nil, "a", "b")
	f.engine.Evaluate(context.Background(), f.orgID)
	f.notifier.err = nil
	f.ev.set(nil, "a")
	f.evaluate(t)
	if got := count(f.notifier.take()); len(got) != 0 {
		t.Errorf("notifications = %v, want none for b", got)
	}
}

func TestEngineConcurrentRuns(t *testing.T) {
	f := newFixture(t)
	f.ev.set(nil, "a", "b", "c")

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			// Concurrent opens of the same alert may conflict; every run
			// must still leave one alert per subject.
			f.engine.Evaluate(context.Background(), f.orgID)
		})
	}
	wg.Wait()
	f.evaluate(t)

	if open := f.open(t); len(open) != 3 {
		t.Errorf("open = %v, want one alert per subject", open)
	}
	got := count(f.notifier.take())
	for _, s := range []string{"a", "b", "c"} {
		if got["alert.opened "+s] != 1 {
			t.Errorf("%s notified %d times", s, got["alert.opened "+s])
		}
	}
	if got["email"] != 3 {
		t.Errorf("emails = %d, want 3", got["email"])
	}
}

func TestEngineDeletedOrganization(t *testing.T) {
	pool := testDB(t)
	engine := NewEngine(pool, NewRegistry(&fakeEvaluator{}), &fakeNotifier{}, "https://dmarc.example.com",
		func() string { return "en" })
	if err := engine.Evaluate(context.Background(), uuid.New()); err != nil {
		t.Errorf("Evaluate of a deleted organization = %v, want nil", err)
	}
}

func TestRules(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('Acme') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID) })

	// Rules of types that are no longer registered are hidden.
	if _, err := pool.Exec(ctx, `INSERT INTO alert_rules (org_id, type) VALUES ($1, 'retired')`, orgID); err != nil {
		t.Fatal(err)
	}
	rules, err := NewRegistry(&fakeEvaluator{}).Rules(ctx, pool, orgID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].Type != "fake" || rules[0].Enabled || string(rules[0].Params) != `{"threshold": 10}` ||
		len(rules[0].ChannelIDs) != 0 {
		t.Errorf("rules = %+v", rules)
	}
}
