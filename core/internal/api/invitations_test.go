package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/notify"
)

// fakeQueue records queued emails. It checks that the invitation is already
// committed, by reading it on a separate connection, when an email is queued.
type fakeQueue struct {
	t    *testing.T
	pool *pgxpool.Pool
	mu   sync.Mutex
	msgs []notify.Message
	err  error
}

func (q *fakeQueue) EnqueueEmail(ctx context.Context, msg notify.Message) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil {
		return q.err
	}
	var n int
	if err := q.pool.QueryRow(context.Background(), `SELECT count(*) FROM invitations WHERE email = $1`,
		msg.To[0]).Scan(&n); err != nil || n != 1 {
		q.t.Errorf("email to %s queued before the invitation was committed (n=%d, err=%v)", msg.To[0], n, err)
	}
	q.msgs = append(q.msgs, msg)
	return nil
}

func (q *fakeQueue) count() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.msgs)
}

func TestInvitationEmails(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	q := &fakeQueue{t: t, pool: pool}
	cfg := &config.Config{PublicURL: "https://dmarc.example.com", SMTP: config.SMTPConfig{Host: "smtp.example.com"}}
	h := testServer(t, pool, cfg, func(s *Server) { s.emails = q })
	base := "/api/v1/orgs/" + orgID.String() + "/invitations"
	admin, viewer := users["admin"], users["viewer"]

	code, inv := do(t, h, admin, http.MethodPost, base, `{"email":"Invitee@Example.com","role":"viewer"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, inv)
	}
	if q.count() != 1 {
		t.Fatalf("queued %d emails, want 1", q.count())
	}
	msg := q.msgs[0]
	if msg.To[0] != "Invitee@Example.com" || !strings.Contains(msg.Subject, "test") ||
		!strings.Contains(msg.Text, "viewer role") || !strings.Contains(msg.Text, "https://dmarc.example.com") {
		t.Errorf("email = %+v", msg)
	}
	resend := base + "/" + inv["id"].(string) + "/resend"

	// Inviting the same address again updates the role without another email.
	if code, _ := do(t, h, admin, http.MethodPost, base, `{"email":"invitee@example.com","role":"admin"}`); code != http.StatusCreated {
		t.Fatalf("re-invite: %d", code)
	}
	if code, _ := do(t, h, admin, http.MethodPost, resend, ``); code != http.StatusTooManyRequests {
		t.Errorf("immediate resend: %d, want 429", code)
	}
	if q.count() != 1 {
		t.Errorf("queued %d emails, want 1", q.count())
	}

	backdate := func() {
		t.Helper()
		if _, err := pool.Exec(context.Background(),
			`UPDATE invitations SET email_sent_at = now() - interval '1 hour' WHERE org_id = $1`, orgID); err != nil {
			t.Fatal(err)
		}
	}
	backdate()
	if code, _ := do(t, h, viewer, http.MethodPost, resend, ``); code != http.StatusForbidden {
		t.Errorf("viewer resend: %d, want 403", code)
	}
	if code, body := do(t, h, admin, http.MethodPost, resend, ``); code != http.StatusNoContent {
		t.Fatalf("resend: %d %v", code, body)
	}
	if q.count() != 2 || !strings.Contains(q.msgs[1].Text, "admin role") {
		t.Errorf("resend queued %d emails: %+v", q.count(), q.msgs)
	}

	// A failed enqueue does not count against the rate limit.
	backdate()
	q.err = errors.New("queue down")
	if code, _ := do(t, h, admin, http.MethodPost, resend, ``); code != http.StatusInternalServerError {
		t.Errorf("resend with queue down: %d, want 500", code)
	}
	q.err = nil
	if code, _ := do(t, h, admin, http.MethodPost, resend, ``); code != http.StatusNoContent {
		t.Errorf("resend after failure: %d, want 204", code)
	}

	// Invitations of other organizations are not found.
	otherOrg, otherUsers := testOrg(t, pool)
	if code, _ := do(t, h, otherUsers["admin"], http.MethodPost,
		"/api/v1/orgs/"+otherOrg.String()+"/invitations/"+inv["id"].(string)+"/resend", ``); code != http.StatusNotFound {
		t.Errorf("resend from another org: %d, want 404", code)
	}
}

func TestInvitationEmailsDisabled(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	q := &fakeQueue{t: t, pool: pool}
	h := testServer(t, pool, &config.Config{}, func(s *Server) { s.emails = q })
	base := "/api/v1/orgs/" + orgID.String() + "/invitations"

	code, inv := do(t, h, users["admin"], http.MethodPost, base, `{"email":"nomail@example.com","role":"viewer"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, inv)
	}
	if code, _ := do(t, h, users["admin"], http.MethodPost, base+"/"+inv["id"].(string)+"/resend", ``); code != http.StatusBadRequest {
		t.Errorf("resend without SMTP: %d, want 400", code)
	}
	if q.count() != 0 {
		t.Errorf("queued %d emails without SMTP", q.count())
	}
}
