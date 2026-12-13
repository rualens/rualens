package sources

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

// failOn handles messages like resultOf, failing the ingest of one message.
func failOn(id func(Message) string, failing string) Handler {
	return func(_ context.Context, m Message) (Result, error) {
		if id(m) == failing {
			return ResultInvalid, errors.New("ingest failed")
		}
		return resultOf(id(m)), nil
	}
}

func TestIMAPDeleteProcessed(t *testing.T) {
	// Reports and messages without one go, malformed reports stay.
	addr := imapTestServer(t, "r1", "n1", "x1", "r2")
	fetchIMAP(t, addr, map[string]any{"delete_processed": true})
	if inbox, _ := folderState(t, addr, "INBOX"); !slices.Equal(inbox, []string{"x1"}) {
		t.Errorf("inbox = %v, want [x1]", inbox)
	}

	// A failed ingest keeps the message and the ones after it.
	addr = imapTestServer(t, "r1", "r2", "r3")
	cfg, sec := imapConfig(t, addr, map[string]any{"delete_processed": true})
	c, err := newIMAP(cfg, sec, true)
	if err != nil {
		t.Fatal(err)
	}
	subject := func(m Message) string { return subjectRe.FindStringSubmatch(string(m.Data))[1] }
	if _, err := c.Fetch(context.Background(), nil, failOn(subject, "r2")); err == nil {
		t.Fatal("Fetch() returned no error")
	}
	if inbox, _ := folderState(t, addr, "INBOX"); !slices.Equal(inbox, []string{"r2", "r3"}) {
		t.Errorf("inbox after failed ingest = %v, want [r2 r3]", inbox)
	}
}

func TestGmailDeleteProcessed(t *testing.T) {
	g := newFakeGmail(t)
	g.add("INBOX", "r1", "n1", "x1", "r2")
	collectGmail(t, g.connector(t, `{"delete_processed":true}`), nil)
	if !slices.Equal(g.trashed, []string{"r1", "n1", "r2"}) || len(g.modified) != 0 {
		t.Errorf("trashed = %v, modified = %v", g.trashed, g.modified)
	}

	g = newFakeGmail(t)
	g.add("INBOX", "r1", "r2", "r3")
	id := func(m Message) string { return m.ID }
	if _, err := g.connector(t, `{"delete_processed":true}`).Fetch(context.Background(), nil, failOn(id, "r2")); err == nil {
		t.Fatal("Fetch() returned no error")
	}
	if !slices.Equal(g.trashed, []string{"r1"}) {
		t.Errorf("trashed after failed ingest = %v, want [r1]", g.trashed)
	}
}

func TestGraphDeleteProcessed(t *testing.T) {
	g := newFakeGraph(t)
	g.add("inbox-id", "r1", "n1", "x1", "r2")
	collect(t, g.connector(t, `{"delete_processed":true}`), nil)
	if !slices.Equal(g.deleted, []string{"r1", "n1", "r2"}) || len(g.read)+len(g.moved) != 0 {
		t.Errorf("deleted = %v, read = %v, moved = %v", g.deleted, g.read, g.moved)
	}
	if _, ok := g.messages["x1"]; !ok {
		t.Error("malformed report was deleted")
	}

	g = newFakeGraph(t)
	g.add("inbox-id", "r1", "r2", "r3")
	id := func(m Message) string { return m.ID }
	if _, err := g.connector(t, `{"delete_processed":true}`).Fetch(context.Background(), nil, failOn(id, "r2")); err == nil {
		t.Fatal("Fetch() returned no error")
	}
	if !slices.Equal(g.deleted, []string{"r1"}) {
		t.Errorf("deleted after failed ingest = %v, want [r1]", g.deleted)
	}
}

func TestValidateDeleteProcessed(t *testing.T) {
	imapCfg := func(extra string) (json.RawMessage, json.RawMessage) {
		return json.RawMessage(`{"host":"mail.example.com","username":"u"` + extra + `}`), json.RawMessage(`{"password":"p"}`)
	}
	for extra, ok := range map[string]bool{
		`,"delete_processed":true`:                            true,
		`,"delete_processed":true,"mark_read":true`:           false,
		`,"delete_processed":true,"move_to":"Done"`:           false,
		`,"delete_processed":true,"delete_non_reports":true`:  false,
		`,"delete_processed":false,"delete_non_reports":true`: true,
	} {
		if err := validateIMAP(imapCfg(extra)); (err == nil) != ok {
			t.Errorf("validateIMAP(%s) = %v", extra, err)
		}
		cfg := json.RawMessage(`{` + extra[1:] + `}`)
		if err := validateGmail(cfg); (err == nil) != ok {
			t.Errorf("validateGmail(%s) = %v", cfg, err)
		}
		if err := validateGraph(cfg); (err == nil) != ok {
			t.Errorf("validateGraph(%s) = %v", cfg, err)
		}
	}
}
