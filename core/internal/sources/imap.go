package sources

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/rualens/rualens/core/internal/apimsg"
)

const (
	imapDialTimeout = 20 * time.Second
	imapBatchSize   = 25
)

// IMAPConfig holds the non-secret settings of an IMAP source.
type IMAPConfig struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	// Security is "tls" (implicit TLS), "starttls" or "none".
	Security string `json:"security"`
	Username string `json:"username"`
	// Folder to read reports from; defaults to INBOX.
	Folder string `json:"folder,omitempty"`
	// MoveTo, when set, is the folder messages with reports are moved to.
	MoveTo string `json:"move_to,omitempty"`
	// MarkRead marks every processed message as read.
	MarkRead bool `json:"mark_read,omitempty"`
	// DeleteNonReports deletes messages without any report.
	DeleteNonReports bool `json:"delete_non_reports,omitempty"`
	// DeleteProcessed deletes every message read once it is imported,
	// except invalid ones.
	DeleteProcessed bool `json:"delete_processed,omitempty"`
	// SkipTLSVerify disables certificate verification (self-signed servers).
	SkipTLSVerify bool `json:"skip_tls_verify,omitempty"`
}

type imapSecret struct {
	Password string `json:"password"`
}

type imapState struct {
	UIDValidity uint32 `json:"uid_validity"`
	LastUID     uint32 `json:"last_uid"`
}

type imapConnector struct {
	cfg      IMAPConfig
	password string
	// folder and moveTo are the configured folders with / replaced by the
	// server's hierarchy delimiter, set by connect.
	folder, moveTo string
}

// mailboxPath returns a folder path separated by / as a mailbox name of a
// server with the given hierarchy delimiter, 0 for a flat namespace.
func mailboxPath(path string, delim rune) string {
	if delim == 0 || delim == '/' {
		return path
	}
	return strings.ReplaceAll(path, "/", string(delim))
}

func parseIMAP(config, secret json.RawMessage) (IMAPConfig, imapSecret, error) {
	var cfg IMAPConfig
	var sec imapSecret
	if err := json.Unmarshal(config, &cfg); err != nil {
		return cfg, sec, fmt.Errorf("invalid IMAP configuration: %w", err)
	}
	if len(secret) > 0 {
		if err := json.Unmarshal(secret, &sec); err != nil {
			return cfg, sec, fmt.Errorf("invalid IMAP credentials: %w", err)
		}
	}
	cfg.Host = strings.TrimSpace(cfg.Host)
	if cfg.Security == "" {
		cfg.Security = "tls"
	}
	if cfg.Port == 0 {
		cfg.Port = 993
		if cfg.Security != "tls" {
			cfg.Port = 143
		}
	}
	if cfg.Folder == "" {
		cfg.Folder = "INBOX"
	}
	return cfg, sec, nil
}

func validateIMAP(config, secret json.RawMessage) error {
	cfg, sec, err := parseIMAP(config, secret)
	if err != nil {
		return err
	}
	switch {
	case cfg.Host == "":
		return apimsg.New("host_required", "host is required")
	case cfg.Port < 1 || cfg.Port > 65535:
		return apimsg.New("port_range", "port is out of range")
	case cfg.Security != "tls" && cfg.Security != "starttls" && cfg.Security != "none":
		return errors.New(`security must be "tls", "starttls" or "none"`)
	case cfg.Username == "":
		return apimsg.New("username_required", "username is required")
	case secret != nil && sec.Password == "":
		return apimsg.New("password_required", "password is required")
	case cfg.MoveTo != "" && cfg.MoveTo == cfg.Folder:
		return apimsg.New("move_to_same_folder", "move_to must differ from folder")
	}
	return validateDeleteProcessed(cfg.DeleteProcessed, cfg.MarkRead, cfg.MoveTo, cfg.DeleteNonReports)
}

func newIMAP(config, secret json.RawMessage) (*imapConnector, error) {
	cfg, sec, err := parseIMAP(config, secret)
	if err != nil {
		return nil, err
	}
	return &imapConnector{cfg: cfg, password: sec.Password}, nil
}

func (c *imapConnector) connect(ctx context.Context) (*imapclient.Client, error) {
	addr := net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port))
	dialer := &net.Dialer{Timeout: imapDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", addr, err)
	}
	tlsCfg := &tls.Config{ServerName: c.cfg.Host, InsecureSkipVerify: c.cfg.SkipTLSVerify} //nolint:gosec // opt-in for self-signed servers
	opts := &imapclient.Options{TLSConfig: tlsCfg}

	var client *imapclient.Client
	switch c.cfg.Security {
	case "tls":
		tlsConn := tls.Client(conn, tlsCfg)
		hctx, cancel := context.WithTimeout(ctx, imapDialTimeout)
		err = tlsConn.HandshakeContext(hctx)
		cancel()
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("tls handshake with %s: %w", addr, err)
		}
		client = imapclient.New(tlsConn, opts)
	case "starttls":
		if client, err = imapclient.NewStartTLS(conn, opts); err != nil {
			conn.Close()
			return nil, fmt.Errorf("starttls with %s: %w", addr, err)
		}
	default:
		client = imapclient.New(conn, opts)
	}

	// Abort blocking network calls when the context is cancelled.
	stop := context.AfterFunc(ctx, func() { client.Close() })
	go func() {
		<-client.Closed()
		stop()
	}()

	if err := client.Login(c.cfg.Username, c.password).Wait(); err != nil {
		client.Close()
		return nil, fmt.Errorf("login: %w", err)
	}
	// LIST "" "" returns the hierarchy delimiter.
	root, err := client.List("", "", nil).Collect()
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("list folders: %w", err)
	}
	var delim rune
	if len(root) > 0 {
		delim = root[0].Delim
	}
	c.folder, c.moveTo = mailboxPath(c.cfg.Folder, delim), mailboxPath(c.cfg.MoveTo, delim)
	return client, nil
}

func (c *imapConnector) Test(ctx context.Context) error {
	client, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	if _, err := client.Select(c.folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return fmt.Errorf("open folder %q: %w", c.folder, err)
	}
	if c.moveTo != "" {
		if err := c.ensureFolder(client, c.moveTo); err != nil {
			return err
		}
	}
	return client.Logout().Wait()
}

func (c *imapConnector) ensureFolder(client *imapclient.Client, name string) error {
	list, err := client.List("", name, nil).Collect()
	if err != nil {
		return fmt.Errorf("list folders: %w", err)
	}
	if len(list) > 0 {
		return nil
	}
	if err := client.Create(name, nil).Wait(); err != nil {
		return fmt.Errorf("create folder %q: %w", name, err)
	}
	return nil
}

func (c *imapConnector) Fetch(ctx context.Context, rawState json.RawMessage, handle Handler) (json.RawMessage, error) {
	var state imapState
	if len(rawState) > 0 {
		_ = json.Unmarshal(rawState, &state)
	}
	save := func() json.RawMessage {
		b, _ := json.Marshal(state)
		return b
	}

	client, err := c.connect(ctx)
	if err != nil {
		return save(), err
	}
	defer client.Close()

	if c.moveTo != "" {
		if err := c.ensureFolder(client, c.moveTo); err != nil {
			return save(), err
		}
	}
	sel, err := client.Select(c.folder, nil).Wait()
	if err != nil {
		return save(), fmt.Errorf("open folder %q: %w", c.folder, err)
	}
	if sel.UIDValidity != state.UIDValidity {
		// UIDs were reset by the server: start over. Already ingested
		// reports are de-duplicated downstream.
		state = imapState{UIDValidity: sel.UIDValidity}
	}

	var uidSet imap.UIDSet
	uidSet.AddRange(imap.UID(state.LastUID+1), 0)
	search, err := client.UIDSearch(&imap.SearchCriteria{UID: []imap.UIDSet{uidSet}}, nil).Wait()
	if err != nil {
		return save(), fmt.Errorf("search: %w", err)
	}
	var uids []imap.UID
	for _, uid := range search.AllUIDs() {
		// "n:*" always matches the highest UID, even if it is below n.
		if uint32(uid) > state.LastUID {
			uids = append(uids, uid)
		}
	}

	section := &imap.FetchItemBodySection{Peek: true}
	for start := 0; start < len(uids); start += imapBatchSize {
		batch := uids[start:min(start+imapBatchSize, len(uids))]
		msgs, err := client.Fetch(imap.UIDSetNum(batch...), &imap.FetchOptions{
			UID:         true,
			BodySection: []*imap.FetchItemBodySection{section},
		}).Collect()
		if err != nil {
			return save(), fmt.Errorf("fetch: %w", err)
		}
		// Servers may return messages in any order.
		byUID := make(map[imap.UID][]byte, len(msgs))
		for _, m := range msgs {
			byUID[m.UID] = m.FindBodySection(section)
		}

		var handled, reports, deleted []imap.UID
		for _, uid := range batch {
			data, ok := byUID[uid]
			if ok {
				res, err := handle(ctx, Message{ID: strconv.FormatUint(uint64(uid), 10), Data: data})
				if err != nil {
					_ = c.apply(client, handled, reports, deleted)
					return save(), err
				}
				handled = append(handled, uid)
				switch {
				case deletes(res, c.cfg.DeleteProcessed, c.cfg.DeleteNonReports):
					deleted = append(deleted, uid)
				case res == ResultReport:
					reports = append(reports, uid)
				}
			}
			// Messages deleted concurrently are skipped as well.
			state.LastUID = uint32(uid)
		}
		if err := c.apply(client, handled, reports, deleted); err != nil {
			return save(), err
		}
	}
	_ = client.Logout().Wait()
	return save(), nil
}

// apply marks the handled messages as read, moves the messages with reports
// and deletes the others to delete, as configured.
func (c *imapConnector) apply(client *imapclient.Client, handled, reports, deleted []imap.UID) error {
	if len(handled) > 0 && c.cfg.MarkRead {
		store := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}
		if err := client.Store(imap.UIDSetNum(handled...), store, nil).Close(); err != nil {
			return fmt.Errorf("mark messages as read: %w", err)
		}
	}
	if len(reports) > 0 && c.moveTo != "" {
		if _, err := client.Move(imap.UIDSetNum(reports...), c.moveTo).Wait(); err != nil {
			return fmt.Errorf("move messages to %q: %w", c.moveTo, err)
		}
	}
	if len(deleted) > 0 {
		uids := imap.UIDSetNum(deleted...)
		store := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}
		if err := client.Store(uids, store, nil).Close(); err != nil {
			return fmt.Errorf("delete messages: %w", err)
		}
		// Without UIDPLUS, EXPUNGE also removes other messages already
		// flagged as deleted in the folder.
		expunge := client.Expunge
		if client.Caps().Has(imap.CapUIDPlus) {
			expunge = func() *imapclient.ExpungeCommand { return client.UIDExpunge(uids) }
		}
		if err := expunge().Close(); err != nil {
			return fmt.Errorf("expunge deleted messages: %w", err)
		}
	}
	return nil
}
