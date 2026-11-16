package api

import (
	"net/http"
	"testing"

	"github.com/rualens/rualens/core/internal/config"
)

func TestCreateSourceOptions(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String()
	create := func(config, extra string) (int, map[string]any) {
		return do(t, h, users["admin"], http.MethodPost, base+"/sources",
			`{"name":"Mailbox","kind":"imap","config":{"host":"imap.example.com","username":"dmarc"`+config+`},"secret":{"password":"p"}`+extra+`}`)
	}

	// Without an interval, a new source is checked once a day.
	code, out := create(`,"delete_processed":true`, ``)
	if code != http.StatusCreated || out["poll_interval_seconds"] != float64(86400) {
		t.Errorf("create: %d %v", code, out)
	}
	if code, out := create(``, `,"poll_interval_seconds":900`); code != http.StatusCreated || out["poll_interval_seconds"] != float64(900) {
		t.Errorf("create with interval: %d %v", code, out)
	}
	for _, bad := range []string{`,"mark_read":true`, `,"move_to":"Done"`, `,"delete_non_reports":true`} {
		if code, _ := create(`,"delete_processed":true`+bad, ``); code != http.StatusBadRequest {
			t.Errorf("delete_processed with %s: %d, want 400", bad, code)
		}
	}
}
