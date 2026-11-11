package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSign(t *testing.T) {
	body := []byte(`{"version":1}`)
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte("1700000000.{\"version\":1}"))
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if got := Sign("secret", 1700000000, body); got != want {
		t.Errorf("Sign = %s, want %s", got, want)
	}
	if Sign("other", 1700000000, body) == want || Sign("secret", 1700000001, body) == want {
		t.Error("signature does not depend on the secret and timestamp")
	}
}

func TestNewEvent(t *testing.T) {
	org := EventOrg{ID: uuid.New(), Name: "Acme"}
	body, err := NewEvent(EventTest, org, map[string]string{"channel": "Hooks"})
	if err != nil {
		t.Fatal(err)
	}
	var ev Event
	if err := json.Unmarshal(body, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Version != EventVersion || ev.Type != EventTest || ev.Org != org || ev.ID == uuid.Nil ||
		ev.CreatedAt.IsZero() || string(ev.Data) != `{"channel":"Hooks"}` {
		t.Errorf("event = %+v", ev)
	}
}

func TestWebhookSend(t *testing.T) {
	var got *http.Request
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	body := []byte(`{"version":1,"type":"test"}`)
	if err := NewWebhookSender(true).Send(context.Background(), srv.URL+"/hook", "s3cret", EventTest, body); err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodPost || got.URL.Path != "/hook" || string(gotBody) != string(body) {
		t.Errorf("request = %s %s %s", got.Method, got.URL, gotBody)
	}
	if got.Header.Get("Content-Type") != "application/json" || got.Header.Get("X-RuaLens-Event") != EventTest {
		t.Errorf("headers = %v", got.Header)
	}
	ts, err := strconv.ParseInt(got.Header.Get("X-RuaLens-Timestamp"), 10, 64)
	if err != nil || time.Since(time.Unix(ts, 0)) > time.Minute {
		t.Errorf("timestamp = %q", got.Header.Get("X-RuaLens-Timestamp"))
	}
	if sig := got.Header.Get("X-RuaLens-Signature"); sig != Sign("s3cret", ts, body) {
		t.Errorf("signature = %q does not verify", sig)
	}
}

func TestWebhookStatus(t *testing.T) {
	tests := []struct {
		status    int
		permanent bool
	}{
		{http.StatusFound, true},
		{http.StatusUnauthorized, true},
		{http.StatusGone, true},
		{http.StatusRequestTimeout, false},
		{http.StatusTooManyRequests, false},
		{http.StatusInternalServerError, false},
		{http.StatusServiceUnavailable, false},
	}
	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/elsewhere" {
					t.Error("redirect was followed")
				}
				if tt.status == http.StatusFound {
					w.Header().Set("Location", "/elsewhere")
				}
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()
			err := NewWebhookSender(true).Send(context.Background(), srv.URL, "s3cret", EventTest, []byte(`{}`))
			var we *WebhookError
			if !errors.As(err, &we) || we.Status != tt.status {
				t.Fatalf("err = %v, want status %d", err, tt.status)
			}
			if IsPermanentWebhookError(err) != tt.permanent {
				t.Errorf("permanent = %v, want %v", !tt.permanent, tt.permanent)
			}
		})
	}
}

func TestWebhookBlocksPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("request reached a loopback server")
	}))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]

	// Names are checked on the address they resolve to.
	for _, url := range []string{srv.URL, "http://localhost:" + port} {
		err := NewWebhookSender(false).Send(context.Background(), url, "s3cret", EventTest, []byte(`{}`))
		if !errors.Is(err, ErrBlockedAddress) || !IsPermanentWebhookError(err) {
			t.Errorf("%s: err = %v, want ErrBlockedAddress", url, err)
		}
	}
}

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.215.14":        true,
		"2606:4700::1111":      true,
		"127.0.0.1":            false,
		"::1":                  false,
		"10.1.2.3":             false,
		"172.16.0.1":           false,
		"192.168.1.1":          false,
		"169.254.169.254":      false,
		"100.64.0.1":           false,
		"0.0.0.0":              false,
		"224.0.0.1":            false,
		"fd00::1":              false,
		"fe80::1":              false,
		"::ffff:127.0.0.1":     false,
		"::ffff:93.184.215.14": true,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("isPublic(%s) = %v, want %v", addr, got, want)
		}
	}
}
