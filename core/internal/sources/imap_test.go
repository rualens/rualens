package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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
	c, err := newIMAP(cfg, sec, true)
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

// fakeService listens on 127.0.0.1 and answers every connection with reply,
// or keeps it open in silence when reply is empty.
func fakeService(t *testing.T, reply string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			if reply != "" {
				conn.Write([]byte(reply))
			}
			// Keep the connection until the client closes it.
			go func() {
				io.Copy(io.Discard, conn)
				conn.Close()
			}()
		}
	}()
	return ln.Addr().String()
}

func TestIMAPConnectErrors(t *testing.T) {
	defer func(d time.Duration) { imapGreetingTimeout = d }(imapGreetingTimeout)
	imapGreetingTimeout = 500 * time.Millisecond

	test := func(addr string, allowPrivate bool, security string) error {
		t.Helper()
		cfg, sec := imapConfig(t, addr, map[string]any{"security": security})
		c, err := newIMAP(cfg, sec, allowPrivate)
		if err != nil {
			t.Fatal(err)
		}
		return c.Test(context.Background())
	}

	// A private address is refused unless allowed, without revealing it.
	addr := imapTestServer(t)
	err := test(addr, false, "none")
	if err == nil || !strings.Contains(err.Error(), "address is not public;") {
		t.Errorf("private address: %v", err)
	}
	if err := test(addr, true, "none"); err != nil {
		t.Errorf("private address allowed: %v", err)
	}

	// Other services get a generic error, without what they answered.
	for _, c := range []struct{ name, reply, security string }{
		{"redis", "-ERR secret banner\r\n", "none"},
		{"http", "HTTP/1.1 400 secret banner\r\n\r\n", "none"},
		{"silent", "", "none"},
		{"starttls", "-ERR secret banner\r\n", "starttls"},
		{"tls", "-ERR secret banner\r\n", "tls"},
	} {
		err := test(fakeService(t, c.reply), true, c.security)
		if !errors.Is(err, errNotIMAP) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", c.name, err)
		}
	}

	// A closed port says so.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()
	if err := test(closed, true, "none"); err == nil || !strings.HasSuffix(err.Error(), "connection refused") {
		t.Errorf("closed port: %v", err)
	}
}

func TestIMAPSkipsLargeMessages(t *testing.T) {
	defer func(n int64) { imapMaxMessageSize = n }(imapMaxMessageSize)
	imapMaxMessageSize = 200

	addr := imapTestServer(t, "s1", "big"+strings.Repeat("x", 300), "s2")
	cfg, sec := imapConfig(t, addr, nil)
	c, err := newIMAP(cfg, sec, true)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	state, err := c.Fetch(context.Background(), nil, func(_ context.Context, m Message) (Result, error) {
		seen = append(seen, subjectRe.FindStringSubmatch(string(m.Data))[1])
		return ResultReport, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, []string{"s1", "s2"}) {
		t.Errorf("handled %v, want [s1 s2]", seen)
	}
	// The large message is not fetched again.
	var st imapState
	if json.Unmarshal(state, &st); st.LastUID != 3 {
		t.Errorf("last UID = %d, want 3", st.LastUID)
	}
	if inbox, _ := folderState(t, addr, "INBOX"); len(inbox) != 3 {
		t.Errorf("inbox = %v, want the three messages", inbox)
	}
}
