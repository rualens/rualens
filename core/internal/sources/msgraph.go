package sources

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/rualens/rualens/core/internal/apimsg"
)

const (
	graphBaseURL = "https://graph.microsoft.com/v1.0"
	// graphPageSize is the number of messages per delta page.
	graphPageSize = 50
	// graphMaxRetries bounds retries of throttled requests.
	graphMaxRetries = 4
	// graphMaxMessageBytes bounds the size of a downloaded message.
	graphMaxMessageBytes = 50 << 20
)

// graphWellKnownFolders are folder names Graph resolves in any mailbox
// language.
var graphWellKnownFolders = map[string]bool{
	"inbox": true, "archive": true, "junkemail": true, "deleteditems": true, "sentitems": true, "drafts": true,
}

// GraphConfig holds the settings of a Microsoft 365 source.
type GraphConfig struct {
	// Mailbox is the address of a shared mailbox; empty reads the mailbox
	// of the account that authorized the source.
	Mailbox string `json:"mailbox,omitempty"`
	// Folder to read reports from, as a path such as "Inbox/DMARC";
	// defaults to Inbox.
	Folder string `json:"folder,omitempty"`
	// MoveTo, when set, is the folder messages with reports are moved to. It
	// is created when missing.
	MoveTo string `json:"move_to,omitempty"`
	// MarkRead marks every processed message as read.
	MarkRead bool `json:"mark_read,omitempty"`
	// DeleteNonReports moves messages without any report to Deleted Items.
	DeleteNonReports bool `json:"delete_non_reports,omitempty"`
	// DeleteProcessed moves every message read to Deleted Items once it is
	// imported, except invalid ones.
	DeleteProcessed bool `json:"delete_processed,omitempty"`
}

type graphState struct {
	FolderID string `json:"folder_id"`
	// Link is the next delta request: a next link while a sync is in
	// progress, or the delta link of the last completed sync.
	Link string `json:"link"`
}

func init() {
	oauthProviders[KindMSGraph] = func(o OAuthOptions) *OAuthProvider {
		if !o.Microsoft.configured() {
			return nil
		}
		tenant := o.MicrosoftTenant
		if tenant == "" {
			tenant = "common"
		}
		base := "https://login.microsoftonline.com/" + url.PathEscape(tenant) + "/oauth2/v2.0"
		return &OAuthProvider{
			Client: o.Microsoft,
			Endpoint: oauth2.Endpoint{
				AuthURL:   base + "/authorize",
				TokenURL:  base + "/token",
				AuthStyle: oauth2.AuthStyleInParams,
			},
			Scopes:     graphScopes,
			AuthParams: []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("prompt", "select_account")},
			Validate:   validateGraph,
			New: func(config json.RawMessage, client *http.Client) (Connector, error) {
				return newGraph(config, client, graphBaseURL)
			},
		}
	}
}

func parseGraph(config json.RawMessage) (GraphConfig, error) {
	var cfg GraphConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return cfg, fmt.Errorf("invalid Microsoft 365 configuration: %w", err)
		}
	}
	cfg.Mailbox = strings.TrimSpace(cfg.Mailbox)
	cfg.Folder = strings.Trim(strings.TrimSpace(cfg.Folder), "/")
	cfg.MoveTo = strings.Trim(strings.TrimSpace(cfg.MoveTo), "/")
	if cfg.Folder == "" {
		cfg.Folder = "Inbox"
	}
	return cfg, nil
}

func graphScopes(config json.RawMessage) []string {
	// User.Read reads the signed-in account.
	scopes := []string{"offline_access", "Mail.ReadWrite", "User.Read"}
	if cfg, err := parseGraph(config); err == nil && cfg.Mailbox != "" {
		scopes = append(scopes, "Mail.ReadWrite.Shared")
	}
	return scopes
}

func validateGraph(config json.RawMessage) error {
	cfg, err := parseGraph(config)
	if err != nil {
		return err
	}
	if cfg.Mailbox != "" {
		if a, err := mail.ParseAddress(cfg.Mailbox); err != nil || a.Address != cfg.Mailbox {
			return apimsg.New("mailbox_invalid", "mailbox must be an email address")
		}
	}
	for _, p := range []string{cfg.Folder, cfg.MoveTo} {
		if strings.Contains(p, "//") {
			return apimsg.New("folder_empty_segment", "folder {folder} has an empty segment", "folder", p)
		}
	}
	if cfg.MoveTo != "" && strings.EqualFold(cfg.MoveTo, cfg.Folder) {
		return apimsg.New("move_to_same_folder", "move_to must differ from folder")
	}
	return validateDeleteProcessed(cfg.DeleteProcessed, cfg.MarkRead, cfg.MoveTo, cfg.DeleteNonReports)
}

type graphConnector struct {
	cfg    GraphConfig
	client *http.Client
	// base is the Graph URL of the mailbox, e.g. .../v1.0/me.
	base string
	// root is the Graph URL, e.g. .../v1.0.
	root string
}

func newGraph(config json.RawMessage, client *http.Client, baseURL string) (*graphConnector, error) {
	cfg, err := parseGraph(config)
	if err != nil {
		return nil, err
	}
	base := baseURL + "/me"
	if cfg.Mailbox != "" {
		base = baseURL + "/users/" + url.PathEscape(cfg.Mailbox)
	}
	return &graphConnector{cfg: cfg, client: client, base: base, root: baseURL}, nil
}

// graphError is an error response of the Graph API.
type graphError struct {
	Status  int
	Code    string
	Message string
}

func (e *graphError) Error() string {
	return fmt.Sprintf("microsoft graph: %s (%s, HTTP %d)", e.Message, e.Code, e.Status)
}

// do sends a request, retrying throttled ones, and decodes a JSON response
// into out when it is not nil. A nil body sends no content.
func (c *graphConnector) do(ctx context.Context, method, rawURL string, body any, out any) error {
	resp, err := c.send(ctx, method, rawURL, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("microsoft graph: decode %s: %w", rawURL, err)
	}
	return nil
}

// send returns a successful response; the caller closes its body.
func (c *graphConnector) send(ctx context.Context, method, rawURL string, body any) (*http.Response, error) {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Prefer", "odata.maxpagesize="+strconv.Itoa(graphPageSize))
		resp, err := c.client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode < 300 {
			return resp, nil
		}
		gerr := readGraphError(resp)
		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) &&
			attempt < graphMaxRetries {
			if err := sleepCtx(ctx, retryAfter(resp.Header.Get("Retry-After"), attempt)); err != nil {
				return nil, err
			}
			continue
		}
		return nil, gerr
	}
}

func readGraphError(resp *http.Response) error {
	defer resp.Body.Close()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body)
	e := &graphError{Status: resp.StatusCode, Code: body.Error.Code, Message: body.Error.Message}
	if e.Message == "" {
		e.Message = http.StatusText(resp.StatusCode)
	}
	return e
}

// retryAfter returns the delay asked by the server, or an exponential
// backoff, capped at one minute.
func retryAfter(header string, attempt int) time.Duration {
	d := time.Second << attempt
	if s, err := strconv.Atoi(header); err == nil && s >= 0 {
		d = time.Duration(s) * time.Second
	}
	return min(d, time.Minute)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// hint adds advice to errors that usually come from the configuration.
func (c *graphConnector) hint(err error) error {
	var ge *graphError
	if !errors.As(err, &ge) {
		return err
	}
	switch {
	case ge.Status == http.StatusForbidden && c.cfg.Mailbox != "":
		return fmt.Errorf("%w; check that the account can access %s and reconnect the source", err, c.cfg.Mailbox)
	case ge.Status == http.StatusNotFound && ge.Code == "ErrorInvalidUser":
		return fmt.Errorf("%w; check the mailbox address", err)
	}
	return err
}

type graphFolder struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// resolveFolder returns the id of a folder path, creating missing folders
// when create is set.
func (c *graphConnector) resolveFolder(ctx context.Context, path string, create bool) (string, error) {
	segments := strings.Split(path, "/")
	var parent string
	for i, name := range segments {
		var (
			id  string
			err error
		)
		if i == 0 && graphWellKnownFolders[strings.ToLower(name)] {
			var f graphFolder
			err = c.do(ctx, http.MethodGet, c.base+"/mailFolders/"+strings.ToLower(name)+"?$select=id", nil, &f)
			id = f.ID
		} else {
			id, err = c.findChild(ctx, parent, name)
			if err == nil && id == "" {
				if !create {
					return "", fmt.Errorf("folder %q not found", path)
				}
				id, err = c.createChild(ctx, parent, name)
			}
		}
		if err != nil {
			return "", fmt.Errorf("resolve folder %q: %w", path, c.hint(err))
		}
		parent = id
	}
	return parent, nil
}

func (c *graphConnector) childrenURL(parent string) string {
	if parent == "" {
		return c.base + "/mailFolders"
	}
	return c.base + "/mailFolders/" + url.PathEscape(parent) + "/childFolders"
}

// findChild returns the id of the child folder with the given name, or ""
// when there is none. Names are compared case-insensitively, like Outlook.
func (c *graphConnector) findChild(ctx context.Context, parent, name string) (string, error) {
	q := url.Values{"$select": {"id,displayName"}, "$top": {"100"}, "includeHiddenFolders": {"true"}}
	next := c.childrenURL(parent) + "?" + q.Encode()
	for next != "" {
		var page struct {
			Value    []graphFolder `json:"value"`
			NextLink string        `json:"@odata.nextLink"`
		}
		if err := c.do(ctx, http.MethodGet, next, nil, &page); err != nil {
			return "", err
		}
		for _, f := range page.Value {
			if strings.EqualFold(f.DisplayName, name) {
				return f.ID, nil
			}
		}
		next = page.NextLink
	}
	return "", nil
}

func (c *graphConnector) createChild(ctx context.Context, parent, name string) (string, error) {
	var f graphFolder
	err := c.do(ctx, http.MethodPost, c.childrenURL(parent), map[string]string{"displayName": name}, &f)
	return f.ID, err
}

// Account returns the address of the signed-in user, which differs from a
// shared mailbox it reads.
func (c *graphConnector) Account(ctx context.Context) (string, error) {
	var me struct {
		Mail              string `json:"mail"`
		UserPrincipalName string `json:"userPrincipalName"`
	}
	if err := c.do(ctx, http.MethodGet, c.root+"/me?$select=mail,userPrincipalName", nil, &me); err != nil {
		return "", err
	}
	return cmp.Or(me.Mail, me.UserPrincipalName), nil
}

func (c *graphConnector) Test(ctx context.Context) error {
	if _, err := c.resolveFolder(ctx, c.cfg.Folder, false); err != nil {
		return err
	}
	if c.cfg.MoveTo != "" {
		if _, err := c.resolveFolder(ctx, c.cfg.MoveTo, true); err != nil {
			return err
		}
	}
	return nil
}

type graphDeltaPage struct {
	Value []struct {
		ID      string          `json:"id"`
		Removed json.RawMessage `json:"@removed"`
	} `json:"value"`
	NextLink  string `json:"@odata.nextLink"`
	DeltaLink string `json:"@odata.deltaLink"`
}

func (c *graphConnector) Fetch(ctx context.Context, rawState json.RawMessage, handle Handler) (json.RawMessage, error) {
	var state graphState
	if len(rawState) > 0 {
		_ = json.Unmarshal(rawState, &state)
	}
	save := func() json.RawMessage {
		b, _ := json.Marshal(state)
		return b
	}

	folderID, err := c.resolveFolder(ctx, c.cfg.Folder, false)
	if err != nil {
		return save(), err
	}
	var moveTo string
	if c.cfg.MoveTo != "" {
		if moveTo, err = c.resolveFolder(ctx, c.cfg.MoveTo, true); err != nil {
			return save(), err
		}
	}
	if state.FolderID != folderID {
		// Another folder: start over. Already ingested reports are
		// de-duplicated downstream.
		state = graphState{FolderID: folderID}
	}
	start := func() string {
		return c.base + "/mailFolders/" + url.PathEscape(folderID) + "/messages/delta?changeType=created&$select=id"
	}
	if state.Link == "" {
		state.Link = start()
	}

	resynced := false
	for {
		var page graphDeltaPage
		err := c.do(ctx, http.MethodGet, state.Link, nil, &page)
		var ge *graphError
		if errors.As(err, &ge) && ge.Status == http.StatusGone && !resynced {
			// The delta token expired: read the whole folder again.
			state.Link, resynced = start(), true
			continue
		}
		if err != nil {
			return save(), fmt.Errorf("list messages: %w", c.hint(err))
		}
		for _, m := range page.Value {
			if m.Removed != nil {
				continue
			}
			if err := c.process(ctx, m.ID, moveTo, handle); err != nil {
				// The page is read again next time; handled messages are
				// de-duplicated.
				return save(), err
			}
		}
		switch {
		case page.NextLink != "":
			state.Link = page.NextLink
		case page.DeltaLink != "":
			state.Link = page.DeltaLink
			return save(), nil
		default:
			return save(), errors.New("microsoft graph: delta response without next or delta link")
		}
	}
}

func (c *graphConnector) process(ctx context.Context, id, moveTo string, handle Handler) error {
	msgURL := c.base + "/messages/" + url.PathEscape(id)
	resp, err := c.send(ctx, http.MethodGet, msgURL+"/$value", nil)
	var ge *graphError
	if errors.As(err, &ge) && ge.Status == http.StatusNotFound {
		// Deleted since it was listed.
		return nil
	}
	if err != nil {
		return fmt.Errorf("download message: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, graphMaxMessageBytes+1))
	resp.Body.Close()
	if err != nil {
		return fmt.Errorf("download message: %w", err)
	}
	if len(data) > graphMaxMessageBytes {
		// Larger than any report: skip it rather than block the source.
		return nil
	}
	res, err := handle(ctx, Message{ID: id, Data: data})
	if err != nil {
		return err
	}
	deleting := deletes(res, c.cfg.DeleteProcessed, c.cfg.DeleteNonReports)
	// Mark first: a moved message gets a new id.
	if c.cfg.MarkRead && !deleting {
		if err := c.do(ctx, http.MethodPatch, msgURL, map[string]bool{"isRead": true}, nil); err != nil {
			return fmt.Errorf("mark message as read: %w", err)
		}
	}
	switch {
	case res == ResultReport && !deleting:
		if moveTo != "" {
			if err := c.do(ctx, http.MethodPost, msgURL+"/move", map[string]string{"destinationId": moveTo}, nil); err != nil {
				return fmt.Errorf("move message: %w", err)
			}
		}
	case deleting:
		err := c.do(ctx, http.MethodDelete, msgURL, nil, nil)
		if err != nil && !(errors.As(err, &ge) && ge.Status == http.StatusNotFound) {
			return fmt.Errorf("delete message: %w", err)
		}
	}
	return nil
}
