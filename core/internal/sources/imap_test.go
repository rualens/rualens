package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// imapTestServer starts an in-memory IMAP server whose INBOX holds one
// message per subject, and returns its address.
func imapTestServer(t *testing.T, subjects ...string) string {
	t.Helper()
	return imapTestServerDelim(t, '/', subjects...)
}

// delimSession reports another hierarchy delimiter than the in-memory
// server's, which keeps mailbox names as they are.
type delimSession struct {
	imapserver.SessionIMAP4rev2
	delim rune
}

func (s delimSession) List(w *imapserver.ListWriter, ref string, patterns []string, options *imap.ListOptions) error {
	if len(patterns) == 0 || len(patterns) == 1 && patterns[0] == "" {
		return w.WriteList(&imap.ListData{Attrs: []imap.MailboxAttr{imap.MailboxAttrNoSelect}, Delim: s.delim})
	}
	return s.SessionIMAP4rev2.List(w, ref, patterns, options)
}

// imapTestServerDelim is imapTestServer for a server with the given
// hierarchy delimiter.
func imapTestServerDelim(t *testing.T, delim rune, subjects ...string) string {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("user", "pass")
	user.Create("INBOX", nil)
	for _, s := range subjects {
		msg := fmt.Sprintf("Subject: %s\r\n\r\nbody\r\n", s)
		if _, err := user.Append("INBOX", bytes.NewReader([]byte(msg)), &imap.AppendOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddUser(user)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			sess := mem.NewSession()
			if delim != '/' {
				sess = delimSession{SessionIMAP4rev2: sess.(imapserver.SessionIMAP4rev2), delim: delim}
			}
			return sess, nil, nil
		},
		InsecureAuth: true,
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().String()
}

func imapConfig(t *testing.T, addr string, extra map[string]any) (json.RawMessage, json.RawMessage) {
	t.Helper()
	host, port, _ := net.SplitHostPort(addr)
	p, _ := strconv.Atoi(port)
	cfg := map[string]any{"host": host, "port": p, "security": "none", "username": "user"}
	for k, v := range extra {
		cfg[k] = v
	}
	b, _ := json.Marshal(cfg)
	return b, json.RawMessage(`{"password":"pass"}`)
}

// folderState returns the subjects in a folder and those flagged as seen.
func folderState(t *testing.T, addr, folder string) (subjects, seen []string) {
	t.Helper()
	c, err := imapclient.DialInsecure(addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login("user", "pass").Wait(); err != nil {
		t.Fatal(err)
	}
	sel, err := c.Select(folder, nil).Wait()
	if err != nil {
		t.Fatal(err)
	}
	if sel.NumMessages == 0 {
		return nil, nil
	}
	msgs, err := c.Fetch(imap.SeqSetNum(seqRange(sel.NumMessages)...), &imap.FetchOptions{Envelope: true, Flags: true}).Collect()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		subjects = append(subjects, m.Envelope.Subject)
		if slices.Contains(m.Flags, imap.FlagSeen) {
			seen = append(seen, m.Envelope.Subject)
		}
	}
	slices.Sort(subjects)
	slices.Sort(seen)
	return subjects, seen
}

func seqRange(n uint32) []uint32 {
	s := make([]uint32, n)
	for i := range s {
		s[i] = uint32(i) + 1
	}
	return s
}

var subjectRe = regexp.MustCompile(`Subject: (\S+)`)

func fetchIMAP(t *testing.T, addr string, extra map[string]any) {
	t.Helper()
	cfg, sec := imapConfig(t, addr, extra)
	if err := validateIMAP(cfg, sec); err != nil {
		t.Fatal(err)
	}
	c, err := newIMAP(cfg, sec)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Fetch(context.Background(), nil, func(_ context.Context, m Message) (Result, error) {
		return resultOf(subjectRe.FindStringSubmatch(string(m.Data))[1]), nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIMAPMessageHandling(t *testing.T) {
	// Only reports are moved; other messages stay unread where they were.
	addr := imapTestServer(t, "r1", "n1", "x1", "r2")
	fetchIMAP(t, addr, map[string]any{"move_to": "Done"})
	inbox, seen := folderState(t, addr, "INBOX")
	done, _ := folderState(t, addr, "Done")
	if !slices.Equal(inbox, []string{"n1", "x1"}) || !slices.Equal(done, []string{"r1", "r2"}) || len(seen) != 0 {
		t.Errorf("inbox = %v, done = %v, seen = %v", inbox, done, seen)
	}

	// Messages are marked as read and reports moved; messages without
	// reports are deleted, malformed reports kept.
	addr = imapTestServer(t, "r1", "n1", "x1", "r2", "n2")
	fetchIMAP(t, addr, map[string]any{"move_to": "Done", "mark_read": true, "delete_non_reports": true})
	inbox, seen = folderState(t, addr, "INBOX")
	done, doneSeen := folderState(t, addr, "Done")
	if !slices.Equal(inbox, []string{"x1"}) || !slices.Equal(seen, []string{"x1"}) {
		t.Errorf("inbox = %v, seen = %v", inbox, seen)
	}
	if !slices.Equal(done, []string{"r1", "r2"}) || !slices.Equal(doneSeen, []string{"r1", "r2"}) {
		t.Errorf("done = %v, seen = %v", done, doneSeen)
	}

	// Every processed message is marked as read; only reports are moved.
	addr = imapTestServer(t, "r1", "n1", "x1")
	fetchIMAP(t, addr, map[string]any{"mark_read": true, "move_to": "Done"})
	inbox, seen = folderState(t, addr, "INBOX")
	done, doneSeen = folderState(t, addr, "Done")
	if !slices.Equal(inbox, []string{"n1", "x1"}) || !slices.Equal(seen, []string{"n1", "x1"}) ||
		!slices.Equal(done, []string{"r1"}) || !slices.Equal(doneSeen, []string{"r1"}) {
		t.Errorf("inbox = %v (seen %v), done = %v (seen %v)", inbox, seen, done, doneSeen)
	}
}

func TestIMAPFolderSeparator(t *testing.T) {
	// On a server with a . delimiter, / in folder paths becomes a dot.
	addr := imapTestServerDelim(t, '.', "r1", "n1")
	fetchIMAP(t, addr, map[string]any{"move_to": "INBOX/DMARC/Processed"})
	if done, _ := folderState(t, addr, "INBOX.DMARC.Processed"); !slices.Equal(done, []string{"r1"}) {
		t.Errorf("INBOX.DMARC.Processed = %v", done)
	}

	for _, c := range []struct {
		path  string
		delim rune
		want  string
	}{
		{"INBOX/DMARC", '.', "INBOX.DMARC"},
		{"INBOX.DMARC", '.', "INBOX.DMARC"},
		{"INBOX/DMARC", '/', "INBOX/DMARC"},
		{"INBOX/DMARC", 0, "INBOX/DMARC"},
	} {
		if got := mailboxPath(c.path, c.delim); got != c.want {
			t.Errorf("mailboxPath(%q, %q) = %q, want %q", c.path, c.delim, got, c.want)
		}
	}
}
