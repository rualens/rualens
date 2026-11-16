package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeGraph is a mailbox with an Inbox (named in Italian, as Graph returns
// the display name in the mailbox language) holding a "DMARC" child folder.
type fakeGraph struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex
	// folders maps folder id to display name and parent id.
	folders map[string][2]string
	// messages maps message id to folder id.
	messages map[string]string
	order    []string
	// deltaVersion invalidates delta links when increased.
	deltaVersion int
	// throttle answers the next n requests with 429.
	throttle int
	moved    []string
	read     []string
	deleted  []string
	requests []string
}

func newFakeGraph(t *testing.T) *fakeGraph {
	g := &fakeGraph{t: t,
		folders:  map[string][2]string{"inbox-id": {"Posta in arrivo", ""}, "dmarc-id": {"DMARC", "inbox-id"}},
		messages: map[string]string{},
	}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGraph) add(folder string, ids ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, id := range ids {
		g.messages[id] = folder
		g.order = append(g.order, id)
	}
}

func (g *fakeGraph) connector(t *testing.T, config string) *graphConnector {
	t.Helper()
	c, err := newGraph(json.RawMessage(config), g.srv.Client(), g.srv.URL+"/v1.0")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (g *fakeGraph) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = append(g.requests, r.Method+" "+r.URL.Path)
	if g.throttle > 0 {
		g.throttle--
		w.Header().Set("Retry-After", "0")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": map[string]string{"code": "TooManyRequests"}})
		return
	}
	if r.URL.Path == "/v1.0/me" {
		writeJSON(w, http.StatusOK, map[string]any{"mail": nil, "userPrincipalName": "dmarc@tenant.example"})
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/v1.0/me/")
	if !ok {
		path, ok = strings.CutPrefix(r.URL.Path, "/v1.0/users/shared@example.com/")
	}
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "ErrorInvalidUser", "message": "no such user"}})
		return
	}
	parts := strings.Split(path, "/")
	switch {
	case path == "mailFolders/inbox":
		writeJSON(w, http.StatusOK, map[string]string{"id": "inbox-id"})
	case len(parts) == 1 && parts[0] == "mailFolders", len(parts) == 3 && parts[2] == "childFolders":
		parent := ""
		if len(parts) == 3 {
			parent = parts[1]
		}
		if r.Method == http.MethodPost {
			var body struct{ DisplayName string }
			json.NewDecoder(r.Body).Decode(&body)
			id := fmt.Sprintf("created-%d", len(g.folders))
			g.folders[id] = [2]string{body.DisplayName, parent}
			writeJSON(w, http.StatusCreated, map[string]string{"id": id, "displayName": body.DisplayName})
			return
		}
		var list []graphFolder
		for id, f := range g.folders {
			if f[1] == parent {
				list = append(list, graphFolder{ID: id, DisplayName: f[0]})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"value": list})
	case len(parts) == 4 && parts[0] == "mailFolders" && parts[3] == "delta":
		g.delta(w, r, parts[1])
	case len(parts) == 3 && parts[0] == "messages" && parts[2] == "$value":
		if _, ok := g.messages[parts[1]]; !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "ErrorItemNotFound"}})
			return
		}
		fmt.Fprintf(w, "Subject: %s\r\n\r\nbody", parts[1])
	case len(parts) == 2 && parts[0] == "messages" && r.Method == http.MethodPatch:
		var body struct{ IsRead bool }
		json.NewDecoder(r.Body).Decode(&body)
		if body.IsRead {
			g.read = append(g.read, parts[1])
		}
		writeJSON(w, http.StatusOK, map[string]string{"id": parts[1]})
	case len(parts) == 2 && parts[0] == "messages" && r.Method == http.MethodDelete:
		delete(g.messages, parts[1])
		g.deleted = append(g.deleted, parts[1])
		w.WriteHeader(http.StatusNoContent)
	case len(parts) == 3 && parts[0] == "messages" && parts[2] == "move":
		var body struct{ DestinationID string }
		json.NewDecoder(r.Body).Decode(&body)
		g.messages[parts[1]] = body.DestinationID
		g.moved = append(g.moved, parts[1])
		writeJSON(w, http.StatusCreated, map[string]string{"id": parts[1]})
	default:
		g.t.Errorf("unexpected request %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotImplemented)
	}
}

// delta pages through the messages of a folder two at a time. Tokens encode
// the version and the position in g.order; a delta link returns the
// messages added after it.
func (g *fakeGraph) delta(w http.ResponseWriter, r *http.Request, folder string) {
	pos, version := 0, g.deltaVersion
	if tok := r.URL.Query().Get("token"); tok != "" {
		fmt.Sscanf(tok, "%d-%d", &version, &pos)
	}
	if version != g.deltaVersion {
		writeJSON(w, http.StatusGone, map[string]any{"error": map[string]string{"code": "SyncStateNotFound", "message": "expired"}})
		return
	}
	var value []map[string]any
	end := pos
	for end < len(g.order) && len(value) < 2 {
		id := g.order[end]
		if g.messages[id] == folder {
			value = append(value, map[string]any{"id": id})
		}
		end++
	}
	link := fmt.Sprintf("%s%s?token=%d-%d", g.srv.URL, r.URL.Path, g.deltaVersion, end)
	resp := map[string]any{"value": value}
	if end < len(g.order) {
		resp["@odata.nextLink"] = link
	} else {
		resp["@odata.deltaLink"] = link
	}
	writeJSON(w, http.StatusOK, resp)
}

// resultOf classifies test messages by id: "n…" holds no report, "x…" a
// malformed report and anything else a report.
func resultOf(id string) Result {
	switch {
	case strings.HasPrefix(id, "n"):
		return ResultNoReport
	case strings.HasPrefix(id, "x"):
		return ResultInvalid
	}
	return ResultReport
}

func collect(t *testing.T, c *graphConnector, state json.RawMessage) ([]string, json.RawMessage) {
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

func TestGraphFetch(t *testing.T) {
	g := newFakeGraph(t)
	g.add("inbox-id", "m1", "m2", "m3")
	g.add("dmarc-id", "other")
	c := g.connector(t, `{}`)

	if err := c.Test(context.Background()); err != nil {
		t.Fatal(err)
	}

	got, state := collect(t, c, nil)
	if !slices.Equal(got, []string{"m1", "m2", "m3"}) {
		t.Errorf("initial sync = %v", got)
	}

	// Only new messages are read with the delta link.
	g.add("inbox-id", "m4")
	got, state = collect(t, c, state)
	if !slices.Equal(got, []string{"m4"}) {
		t.Errorf("delta sync = %v", got)
	}

	// An expired delta link reads the folder again.
	g.mu.Lock()
	g.deltaVersion++
	g.mu.Unlock()
	got, _ = collect(t, c, state)
	if !slices.Equal(got, []string{"m1", "m2", "m3", "m4"}) {
		t.Errorf("resync = %v", got)
	}
}

func TestGraphFetchError(t *testing.T) {
	g := newFakeGraph(t)
	g.add("inbox-id", "m1", "m2", "m3")
	c := g.connector(t, `{}`)

	// A failing handler keeps the page, so nothing is lost.
	var seen []string
	state, err := c.Fetch(context.Background(), nil, func(_ context.Context, m Message) (Result, error) {
		seen = append(seen, m.ID)
		if m.ID == "m2" {
			return ResultInvalid, fmt.Errorf("ingest failed")
		}
		return ResultReport, nil
	})
	if err == nil {
		t.Fatal("Fetch() returned no error")
	}
	got, _ := collect(t, c, state)
	if !slices.Equal(got, []string{"m1", "m2", "m3"}) {
		t.Errorf("after error = %v (seen %v)", got, seen)
	}
}

func TestGraphMoveAndFolders(t *testing.T) {
	g := newFakeGraph(t)
	g.add("dmarc-id", "m1", "m2")
	g.add("inbox-id", "x")
	c := g.connector(t, `{"folder":"inbox/dmarc","move_to":"Processed/DMARC"}`)

	got, _ := collect(t, c, nil)
	if !slices.Equal(got, []string{"m1", "m2"}) {
		t.Errorf("fetch = %v", got)
	}
	// Missing folders of the target path are created.
	var processed, target string
	for id, f := range g.folders {
		if f == [2]string{"Processed", ""} {
			processed = id
		}
	}
	for id, f := range g.folders {
		if processed != "" && f == [2]string{"DMARC", processed} {
			target = id
		}
	}
	if target == "" {
		t.Fatalf("folders = %v, want Processed/DMARC", g.folders)
	}
	if !slices.Equal(g.moved, []string{"m1", "m2"}) || g.messages["m1"] != target || g.messages["m2"] != target {
		t.Errorf("moved = %v, messages = %v", g.moved, g.messages)
	}

	// The existing target is reused on the next run.
	n := len(g.folders)
	collect(t, c, nil)
	if len(g.folders) != n {
		t.Errorf("folders = %v, created again", g.folders)
	}

	if err := g.connector(t, `{"folder":"Missing"}`).Test(context.Background()); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("Test() with missing folder = %v", err)
	}
}

func TestGraphMessageHandling(t *testing.T) {
	g := newFakeGraph(t)
	g.add("inbox-id", "r1", "n1", "x1", "r2")

	// By default only reports are moved; nothing is marked or deleted.
	got, _ := collect(t, g.connector(t, `{"move_to":"Done"}`), nil)
	if !slices.Equal(got, []string{"r1", "n1", "x1", "r2"}) {
		t.Errorf("fetch = %v", got)
	}
	if !slices.Equal(g.moved, []string{"r1", "r2"}) || len(g.read) != 0 || len(g.deleted) != 0 {
		t.Errorf("moved = %v, read = %v, deleted = %v", g.moved, g.read, g.deleted)
	}

	g = newFakeGraph(t)
	g.add("inbox-id", "r1", "n1", "x1", "r2")
	collect(t, g.connector(t, `{"mark_read":true,"delete_non_reports":true}`), nil)
	// Every processed message is marked as read, except deleted ones.
	if len(g.moved) != 0 || !slices.Equal(g.read, []string{"r1", "x1", "r2"}) || !slices.Equal(g.deleted, []string{"n1"}) {
		t.Errorf("moved = %v, read = %v, deleted = %v", g.moved, g.read, g.deleted)
	}
	if _, ok := g.messages["x1"]; !ok {
		t.Error("malformed report was deleted")
	}

	// Marking happens before the move, which changes the message id.
	g = newFakeGraph(t)
	g.add("inbox-id", "r1")
	collect(t, g.connector(t, `{"mark_read":true,"move_to":"Done"}`), nil)
	var order []string
	for _, r := range g.requests {
		if strings.HasPrefix(r, "PATCH") || strings.HasSuffix(r, "/move") {
			order = append(order, strings.Fields(r)[0])
		}
	}
	if !slices.Equal(order, []string{"PATCH", "POST"}) {
		t.Errorf("requests = %v, want mark then move", order)
	}
}

func TestGraphSharedMailbox(t *testing.T) {
	g := newFakeGraph(t)
	g.add("inbox-id", "m1")
	got, _ := collect(t, g.connector(t, `{"mailbox":"shared@example.com"}`), nil)
	if !slices.Equal(got, []string{"m1"}) {
		t.Errorf("shared mailbox fetch = %v", got)
	}
	err := g.connector(t, `{"mailbox":"nobody@example.com"}`).Test(context.Background())
	if err == nil || !strings.Contains(err.Error(), "check the mailbox address") {
		t.Errorf("Test() with unknown mailbox = %v", err)
	}
	if s := graphScopes(json.RawMessage(`{"mailbox":"shared@example.com"}`)); !slices.Contains(s, "Mail.ReadWrite.Shared") {
		t.Errorf("scopes = %v", s)
	}
	// The account is the signed-in user, not the shared mailbox; without a
	// mail address it is the user principal name.
	if a, err := g.connector(t, `{"mailbox":"shared@example.com"}`).Account(context.Background()); a != "dmarc@tenant.example" || err != nil {
		t.Errorf("Account() = %q, %v", a, err)
	}
}

func TestGraphThrottling(t *testing.T) {
	g := newFakeGraph(t)
	g.add("inbox-id", "m1")
	g.throttle = 2
	got, _ := collect(t, g.connector(t, `{}`), nil)
	if !slices.Equal(got, []string{"m1"}) {
		t.Errorf("fetch = %v", got)
	}

	g.throttle = graphMaxRetries + 1
	if err := g.connector(t, `{}`).Test(context.Background()); err == nil {
		t.Error("Test() succeeded while always throttled")
	}
}

func TestValidateGraph(t *testing.T) {
	for config, ok := range map[string]bool{
		`{}`: true,
		`{"mailbox":"dmarc@example.com","folder":"Inbox/DMARC","move_to":"Done"}`: true,
		`{"mailbox":"not an address"}`:                                            false,
		`{"folder":"Inbox//DMARC"}`:                                               false,
		`{"folder":"DMARC","move_to":"dmarc"}`:                                    false,
		`{"folder":1}`:                                                            false,
	} {
		if err := validateGraph(json.RawMessage(config)); (err == nil) != ok {
			t.Errorf("validateGraph(%s) = %v", config, err)
		}
	}
}
