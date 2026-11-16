package api

import (
	"net/http"
	"testing"

	"github.com/rualens/rualens/core/internal/config"
)

func TestUserLocale(t *testing.T) {
	pool := testDB(t)
	_, users := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	viewer := users["viewer"]
	locale := func() *string {
		t.Helper()
		var me struct {
			User struct {
				ID     string  `json:"id"`
				Locale *string `json:"locale"`
			} `json:"user"`
		}
		if code, body := doJSON(t, h, viewer, http.MethodGet, "/api/v1/me", ``, &me); code != http.StatusOK || me.User.ID != viewer.String() {
			t.Fatalf("me: %d %s", code, body)
		}
		return me.User.Locale
	}

	if l := locale(); l != nil {
		t.Errorf("new user locale = %q, want null", *l)
	}
	if code, out := do(t, h, viewer, http.MethodPatch, "/api/v1/me", `{"locale":"EN"}`); code != http.StatusOK || out["locale"] != "en" {
		t.Errorf("set: %d %v", code, out)
	}
	if l := locale(); l == nil || *l != "en" {
		t.Errorf("locale = %v, want en", l)
	}
	for _, body := range []string{`{"locale":"xx"}`, `{"locale":"en-US"}`, `{"locale":1}`, `{}`} {
		if code, _ := do(t, h, viewer, http.MethodPatch, "/api/v1/me", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, code)
		}
	}
	if l := locale(); l == nil || *l != "en" {
		t.Errorf("locale after rejected updates = %v, want en", l)
	}
	if code, out := do(t, h, viewer, http.MethodPatch, "/api/v1/me", `{"locale":null}`); code != http.StatusOK || out["locale"] != nil {
		t.Errorf("clear: %d %v", code, out)
	}
	if l := locale(); l != nil {
		t.Errorf("cleared locale = %q, want null", *l)
	}
}
