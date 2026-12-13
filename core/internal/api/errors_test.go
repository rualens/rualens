package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rualens/rualens/core/internal/apimsg"
)

// TestErrorKeys checks that errors carry the key and params of their
// message, which the UI translates, next to the English message.
func TestErrorKeys(t *testing.T) {
	type body struct {
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Key     string         `json:"key"`
			Params  map[string]any `json:"params"`
		} `json:"error"`
	}
	for _, c := range []struct {
		err                error
		status             int
		code, message, key string
		params             map[string]any
	}{
		{invalid("domains_count", "domains must list between 1 and {max} domains", "max", 500), http.StatusBadRequest,
			"bad_request", "domains must list between 1 and 500 domains", "domains_count", map[string]any{"max": 500.0}},
		{conflict("domain_exists", "domain already exists"), http.StatusConflict, "conflict", "domain already exists", "domain_exists", nil},
		{coded(http.StatusGone, "gone", "deleted"), http.StatusGone, "gone", "deleted", "gone", nil},
		// A validation error of another package keeps its key, even wrapped.
		{invalidErr(fmt.Errorf("invalid IMAP configuration: %w", apimsg.New("host_required", "host is required"))), http.StatusBadRequest,
			"bad_request", "invalid IMAP configuration: host is required", "host_required", nil},
		// Errors for developers have none.
		{badRequest("invalid JSON body: %v", "EOF"), http.StatusBadRequest, "bad_request", "invalid JSON body: EOF", "", nil},
		{invalidErr(fmt.Errorf("plain")), http.StatusBadRequest, "bad_request", "plain", "", nil},
	} {
		rec := httptest.NewRecorder()
		writeError(rec, httptest.NewRequest(http.MethodGet, "/", nil), c.err)
		var b body
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
			t.Fatal(err)
		}
		e := b.Error
		if rec.Code != c.status || e.Code != c.code || e.Message != c.message || e.Key != c.key || len(e.Params) != len(c.params) {
			t.Errorf("%v: %d %+v", c.err, rec.Code, e)
		}
		for k, v := range c.params {
			if e.Params[k] != v {
				t.Errorf("%v: params[%s] = %v, want %v", c.err, k, e.Params[k], v)
			}
		}
	}
}
