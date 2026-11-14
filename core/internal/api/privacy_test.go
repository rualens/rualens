package api

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/privacy"
)

type recordingRedactions struct {
	mu   sync.Mutex
	orgs []uuid.UUID
}

func (r *recordingRedactions) EnqueueRedactForensic(_ context.Context, orgID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.orgs = append(r.orgs, orgID)
	return nil
}

func TestPrivacySettings(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	orgID, users := testOrg(t, pool)
	_, otherUsers := testOrg(t, pool)
	if _, err := pool.Exec(ctx, `UPDATE organizations SET forensic_redaction = false WHERE id = $1`, orgID); err != nil {
		t.Fatal(err)
	}
	q := &recordingRedactions{}
	h := testServer(t, pool, &config.Config{}, func(s *Server) { s.redactions = q })
	path := "/api/v1/orgs/" + orgID.String() + "/settings/privacy"

	var st privacy.Status
	if code, body := doJSON(t, h, users["viewer"], http.MethodGet, path, ``, &st); code != http.StatusOK || st.ForensicRedaction {
		t.Fatalf("get: %d %s", code, body)
	}
	for _, role := range []string{"viewer", "admin"} {
		if code, _ := do(t, h, users[role], http.MethodPatch, path, `{"forensic_redaction": true}`); code != http.StatusForbidden {
			t.Errorf("%s patch: %d, want 403", role, code)
		}
	}
	if code, _ := do(t, h, otherUsers["owner"], http.MethodPatch, path, `{"forensic_redaction": true}`); code != http.StatusNotFound {
		t.Errorf("other org patch: %d, want 404", code)
	}
	if code, _ := do(t, h, users["owner"], http.MethodPatch, path, `{"redact": true}`); code != http.StatusBadRequest {
		t.Errorf("unknown field: %d, want 400", code)
	}
	if len(q.orgs) != 0 {
		t.Fatalf("redaction queued by rejected requests: %v", q.orgs)
	}

	if code, body := doJSON(t, h, users["owner"], http.MethodPatch, path, `{"forensic_redaction": true}`, &st); code != http.StatusOK || !st.ForensicRedaction {
		t.Fatalf("turn on: %d %s", code, body)
	}
	if len(q.orgs) != 1 || q.orgs[0] != orgID {
		t.Errorf("queued = %v, want [%s]", q.orgs, orgID)
	}
	if code, body := doJSON(t, h, users["owner"], http.MethodPatch, path, `{"forensic_redaction": false}`, &st); code != http.StatusOK || st.ForensicRedaction {
		t.Fatalf("turn off: %d %s", code, body)
	}
	if len(q.orgs) != 1 {
		t.Errorf("turning off queued a redaction: %v", q.orgs)
	}
}
