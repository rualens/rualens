package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/crypto"
	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/ingest"
	"github.com/rualens/rualens/core/internal/notify"
	"github.com/rualens/rualens/core/internal/sources"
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

func TestWebhookRetryDelay(t *testing.T) {
	for n, base := range map[int]time.Duration{
		0:  30 * time.Second,
		1:  time.Minute,
		2:  2 * time.Minute,
		6:  32 * time.Minute,
		7:  time.Hour,
		20: time.Hour,
	} {
		if d := webhookRetryDelay(n); d < base || d >= base+base/10 {
			t.Errorf("webhookRetryDelay(%d) = %v, want %v plus up to 10%%", n, d, base)
		}
	}
	task := asynq.NewTask(TypeDeliverWebhook, nil)
	if d := retryDelay(3, nil, task); d < 4*time.Minute || d > 5*time.Minute {
		t.Errorf("retryDelay(webhook, 3) = %v", d)
	}
}

func TestDeliverWebhook(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	box, err := crypto.NewBox(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}

	status := http.StatusNoContent
	var gotSignature string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSignature = r.Header.Get("X-RuaLens-Signature")
		w.WriteHeader(status)
	}))
	defer receiver.Close()

	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('test') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID) })
	channelID := uuid.New()
	secret, err := box.Seal([]byte(`{"signing_secret":"0123456789abcdef"}`), channelID[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO notification_channels (id, org_id, name, kind, config, secret)
		VALUES ($1, $2, 'Hooks', 'webhook', $3, $4)`,
		channelID, orgID, `{"url":"`+receiver.URL+`"}`, secret); err != nil {
		t.Fatal(err)
	}

	w := NewWorker(pool, box, nil, nil, nil, notify.NewWebhookSender(true), nil, nil, nil)
	body, err := notify.NewEvent(notify.EventTest, notify.EventOrg{ID: orgID, Name: "test"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(webhookPayload{ChannelID: channelID, EventType: notify.EventTest, Body: body})
	task := asynq.NewTask(TypeDeliverWebhook, payload)

	outcome := func() (string, string) {
		t.Helper()
		var status, lastErr string
		if err := pool.QueryRow(ctx, `SELECT last_delivery_status, last_delivery_error FROM notification_channels WHERE id = $1`,
			channelID).Scan(&status, &lastErr); err != nil {
			t.Fatal(err)
		}
		return status, lastErr
	}

	if err := w.handleDeliverWebhook(ctx, task); err != nil {
		t.Fatalf("delivery failed: %v", err)
	}
	if !strings.HasPrefix(gotSignature, "sha256=") {
		t.Errorf("signature = %q", gotSignature)
	}
	if s, e := outcome(); s != "ok" || e != "" {
		t.Errorf("outcome = %s %q, want ok", s, e)
	}

	// Server errors are retried.
	status = http.StatusServiceUnavailable
	err = w.handleDeliverWebhook(ctx, task)
	if err == nil || errors.Is(err, asynq.SkipRetry) {
		t.Errorf("503: err = %v, want a retryable error", err)
	}
	if s, e := outcome(); s != "error" || !strings.Contains(e, "503") {
		t.Errorf("outcome = %s %q, want error 503", s, e)
	}

	// Client errors are not.
	status = http.StatusGone
	if err := w.handleDeliverWebhook(ctx, task); !errors.Is(err, asynq.SkipRetry) {
		t.Errorf("410: err = %v, want SkipRetry", err)
	}

	// Deliveries to a deleted channel are dropped.
	if _, err := pool.Exec(ctx, `DELETE FROM notification_channels WHERE id = $1`, channelID); err != nil {
		t.Fatal(err)
	}
	if err := w.handleDeliverWebhook(ctx, task); err != nil {
		t.Errorf("deleted channel: err = %v, want nil", err)
	}
}

func TestDeliverChat(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	box, err := crypto.NewBox(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	var got []byte
	var signature string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		signature = r.Header.Get("X-RuaLens-Signature")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer receiver.Close()

	var orgID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('test') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DELETE FROM organizations WHERE id = $1`, orgID) })
	channelID := uuid.New()
	secret, err := box.Seal([]byte(`{"url":"`+receiver.URL+`/services/secret-token"}`), channelID[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO notification_channels (id, org_id, name, kind, config, secret)
		VALUES ($1, $2, 'Chat', 'slack', '{}', $3)`, channelID, orgID, secret); err != nil {
		t.Fatal(err)
	}
	w := NewWorker(pool, box, nil, nil, nil, notify.NewWebhookSender(true), nil, nil, nil)
	body := []byte(`{"text":"hello"}`)
	err = w.DeliverWebhook(ctx, channelID, "alert.opened", body)
	if !notify.IsPermanentWebhookError(err) {
		t.Errorf("400: err = %v, want a permanent error", err)
	}
	if string(got) != string(body) || signature != "" {
		t.Errorf("posted %s with signature %q, want the body unsigned", got, signature)
	}
	var status, lastErr string
	if err := pool.QueryRow(ctx, `SELECT last_delivery_status, last_delivery_error FROM notification_channels WHERE id = $1`,
		channelID).Scan(&status, &lastErr); err != nil {
		t.Fatal(err)
	}
	if status != "error" || strings.Contains(lastErr, "secret-token") {
		t.Errorf("outcome = %s %q", status, lastErr)
	}

	// A failed connection does not reveal the URL either.
	receiver.Close()
	err = w.DeliverWebhook(ctx, channelID, "alert.opened", body)
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Errorf("unreachable: err = %v", err)
	}
}

func TestMessageResult(t *testing.T) {
	imported := ingest.Outcome{Status: ingest.StatusImported}
	duplicate := ingest.Outcome{Status: ingest.StatusDuplicate}
	broken := ingest.Outcome{Status: ingest.StatusInvalid}
	none := ingest.Outcome{Status: ingest.StatusInvalid, NoReport: true}
	for _, tc := range []struct {
		outcomes []ingest.Outcome
		want     sources.Result
	}{
		{[]ingest.Outcome{imported}, sources.ResultReport},
		{[]ingest.Outcome{duplicate}, sources.ResultReport},
		{[]ingest.Outcome{broken, imported}, sources.ResultReport},
		{[]ingest.Outcome{broken}, sources.ResultInvalid},
		{[]ingest.Outcome{none}, sources.ResultNoReport},
	} {
		if got := messageResult(tc.outcomes); got != tc.want {
			t.Errorf("messageResult(%+v) = %v, want %v", tc.outcomes, got, tc.want)
		}
	}
}
