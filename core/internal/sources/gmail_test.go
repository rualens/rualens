package sources

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeGmail is a mailbox with system labels and a history of added
// messages.
type fakeGmail struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex
	// labels maps label id to name.
	labels map[string]string
	// messages maps message id to its labels.
	messages map[string][]string
	order    []string
	// added records, per history id, the message that was added.
	added []string
	// expired makes history requests fail with 404.
	expired  bool
	throttle int
	trashed  []string
	modified []string
}

func newFakeGmail(t *testing.T) *fakeGmail {
	g := &fakeGmail{t: t,
		labels:   map[string]string{"INBOX": "INBOX", "UNREAD": "UNREAD", "Label_1": "DMARC"},
		messages: map[string][]string{},
	}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGmail) add(label string, ids ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, id := range ids {
		g.messages[id] = []string{label, "UNREAD"}
		g.order = append(g.order, id)
		g.added = append(g.added, id)
	}
}

func (g *fakeGmail) connector(t *testing.T, config string) *gmailConnector {
	t.Helper()
	c, err := newGmail(json.RawMessage(config), g.srv.Client(), g.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (g *fakeGmail) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.throttle > 0 {
		g.throttle--
		w.Header().Set("Retry-After", "0")
		writeJSON(w, http.StatusForbidden, map[string]any{"error": map[string]any{
			"message": "slow down", "errors": []map[string]string{{"reason": "userRateLimitExceeded"}}}})
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	q := r.URL.Query()
	switch {
	case r.URL.Path == "/profile":
		writeJSON(w, http.StatusOK, map[string]string{"historyId": strconv.Itoa(len(g.added)), "emailAddress": "Reports@Gmail.example"})
	case r.URL.Path == "/labels" && r.Method == http.MethodGet:
		var list []gmailLabel
		for id, name := range g.labels {
			list = append(list, gmailLabel{ID: id, Name: name})
		}
		writeJSON(w, http.StatusOK, map[string]any{"labels": list})
	case r.URL.Path == "/labels" && r.Method == http.MethodPost:
		var body struct{ Name string }
		json.NewDecoder(r.Body).Decode(&body)
		id := fmt.Sprintf("Label_%d", len(g.labels))
		g.labels[id] = body.Name
		writeJSON(w, http.StatusOK, gmailLabel{ID: id, Name: body.Name})
	case r.URL.Path == "/messages":
		// Two messages per page; the page token is the next position.
		pos, _ := strconv.Atoi(q.Get("pageToken"))
		var list []map[string]string
		end := pos
		for end < len(g.order) && len(list) < 2 {
			id := g.order[end]
			if slices.Contains(g.messages[id], q.Get("labelIds")) {
				list = append(list, map[string]string{"id": id})
			}
			end++
		}
		resp := map[string]any{"messages": list}
		if end < len(g.order) {
			resp["nextPageToken"] = strconv.Itoa(end)
		}
		writeJSON(w, http.StatusOK, resp)
	case r.URL.Path == "/history":
		if g.expired {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"message": "expired"}})
			return
		}
		start, _ := strconv.Atoi(q.Get("startHistoryId"))
		var history []map[string]any
		for _, id := range g.added[start:] {
			history = append(history, map[string]any{"messagesAdded": []map[string]any{
				{"message": map[string]any{"id": id, "labelIds": g.messages[id]}}}})
		}
		writeJSON(w, http.StatusOK, map[string]any{"history": history, "historyId": strconv.Itoa(len(g.added))})
	case len(parts) == 2 && parts[0] == "messages":
		labels, ok := g.messages[parts[1]]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"message": "not found"}})
			return
		}
		raw := base64.URLEncoding.EncodeToString(fmt.Appendf(nil, "Subject: %s\r\n\r\nbody", parts[1]))
		writeJSON(w, http.StatusOK, map[string]any{"raw": raw, "labelIds": labels})
	case len(parts) == 3 && parts[2] == "trash":
		delete(g.messages, parts[1])
		g.trashed = append(g.trashed, parts[1])
		writeJSON(w, http.StatusOK, map[string]string{"id": parts[1]})
	case len(parts) == 3 && parts[2] == "modify":
		var body struct{ AddLabelIDs, RemoveLabelIDs []string }
		json.NewDecoder(r.Body).Decode(&body)
		labels := slices.DeleteFunc(g.messages[parts[1]], func(l string) bool { return slices.Contains(body.RemoveLabelIDs, l) })
		g.messages[parts[1]] = append(labels, body.AddLabelIDs...)
		g.modified = append(g.modified, parts[1])
		writeJSON(w, http.StatusOK, map[string]string{"id": parts[1]})
	default:
		g.t.Errorf("unexpected request %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotImplemented)
	}
}

func collectGmail(t *testing.T, c *gmailConnector, state json.RawMessage) ([]string, json.RawMessage) {
	t.Helper()
	var got []string
	state, err := c.Fetch(context.Background(), state, func(_ context.Context, m Message) (Result, error) {
		if !strings.HasPrefix(string(m.Data), "Subject: "+m.ID) {
			t.Errorf("message %s data = %q", m.ID, m.Data)
		}
		got = append(got, m.ID)
		return resultOf(m.ID), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, state
}

func TestGmailFetch(t *testing.T) {
	g := newFakeGmail(t)
	g.add("INBOX", "r1", "r2", "r3")
	g.add("Label_1", "other")
	c := g.connector(t, `{}`)
	if err := c.Test(context.Background()); err != nil {
		t.Fatal(err)
	}

	got, state := collectGmail(t, c, nil)
	if !slices.Equal(got, []string{"r1", "r2", "r3"}) {
		t.Errorf("initial sync = %v", got)
	}

	// New messages come from the history; others labels are ignored.
	g.add("INBOX", "r4")
	g.add("Label_1", "other2")
	got, state = collectGmail(t, c, state)
	if !slices.Equal(got, []string{"r4"}) {
		t.Errorf("history sync = %v", got)
	}

	// An expired history lists the label again.
	g.expired = true
	got, _ = collectGmail(t, c, state)
	if !slices.Equal(got, []string{"r1", "r2", "r3", "r4"}) {
		t.Errorf("resync = %v", got)
	}

	// A label read by name.
	got, _ = collectGmail(t, g.connector(t, `{"label":"dmarc"}`), nil)
	if !slices.Equal(got, []string{"other", "other2"}) {
		t.Errorf("label sync = %v", got)
	}
	if err := g.connector(t, `{"label":"Missing"}`).Test(context.Background()); err == nil {
		t.Error("Test() accepted a missing label")
	}
}

func TestGmailMessageHandling(t *testing.T) {
	g := newFakeGmail(t)
	g.add("INBOX", "r1", "n1", "x1", "r2")
	collectGmail(t, g.connector(t, `{"move_to":"Processed","mark_read":true,"delete_non_reports":true}`), nil)

	var processed string
	for id, name := range g.labels {
		if name == "Processed" {
			processed = id
		}
	}
	if processed == "" {
		t.Fatal("Processed label not created")
	}
	want := map[string][]string{
		"r1": {processed},
		"r2": {processed},
		"x1": {"INBOX"},
	}
	for id, labels := range want {
		if !slices.Equal(g.messages[id], labels) {
			t.Errorf("labels of %s = %v, want %v", id, g.messages[id], labels)
		}
	}
	if !slices.Equal(g.trashed, []string{"n1"}) {
		t.Errorf("trashed = %v", g.trashed)
	}

	// Without options, messages are left alone.
	g = newFakeGmail(t)
	g.add("INBOX", "r1", "n1")
	collectGmail(t, g.connector(t, `{}`), nil)
	if len(g.modified)+len(g.trashed) != 0 {
		t.Errorf("modified = %v, trashed = %v", g.modified, g.trashed)
	}
}

func TestGmailErrors(t *testing.T) {
	g := newFakeGmail(t)
	g.add("INBOX", "r1", "r2", "r3")
	c := g.connector(t, `{}`)

	// A failing handler keeps the page.
	state, err := c.Fetch(context.Background(), nil, func(_ context.Context, m Message) (Result, error) {
		if m.ID == "r2" {
			return ResultInvalid, fmt.Errorf("ingest failed")
		}
		return ResultReport, nil
	})
	if err == nil {
		t.Fatal("Fetch() returned no error")
	}
	got, _ := collectGmail(t, c, state)
	if !slices.Equal(got, []string{"r1", "r2", "r3"}) {
		t.Errorf("after error = %v", got)
	}

	// Rate limits are retried.
	g.throttle = 2
	if err := c.Test(context.Background()); err != nil {
		t.Errorf("Test() while throttled = %v", err)
	}
	g.throttle = gmailMaxRetries + 1
	if err := c.Test(context.Background()); err == nil {
		t.Error("Test() succeeded while always throttled")
	}
}

func TestValidateGmail(t *testing.T) {
	for config, ok := range map[string]bool{
		`{}`: true,
		`{"label":"DMARC","move_to":"Done","mark_read":true,"delete_non_reports":true}`: true,
		`{"label":"DMARC","move_to":"dmarc"}`:                                           false,
		`{"label":1}`:                                                                   false,
	} {
		if err := validateGmail(json.RawMessage(config)); (err == nil) != ok {
			t.Errorf("validateGmail(%s) = %v", config, err)
		}
	}
}

func TestGmailAccount(t *testing.T) {
	g := newFakeGmail(t)
	if a, err := g.connector(t, `{}`).Account(context.Background()); a != "Reports@Gmail.example" || err != nil {
		t.Errorf("Account() = %q, %v", a, err)
	}
}
