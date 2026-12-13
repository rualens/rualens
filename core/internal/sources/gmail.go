package sources

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/oauth2"

	"github.com/rualens/rualens/core/internal/apimsg"
)

const (
	gmailBaseURL = "https://gmail.googleapis.com/gmail/v1/users/me"
	// gmailPageSize is the number of message ids per list page.
	gmailPageSize = 100
	// gmailMaxRetries bounds retries of rate limited requests.
	gmailMaxRetries = 4
)

// GmailConfig holds the settings of a Gmail source.
type GmailConfig struct {
	// Label to read reports from, by name or id; defaults to INBOX.
	Label string `json:"label,omitempty"`
	// MoveTo, when set, is the label messages with reports get instead of
	// Label. It is created when missing.
	MoveTo string `json:"move_to,omitempty"`
	// MarkRead marks every processed message as read.
	MarkRead bool `json:"mark_read,omitempty"`
	// DeleteNonReports moves messages without any report to the Trash.
	DeleteNonReports bool `json:"delete_non_reports,omitempty"`
	// DeleteProcessed moves every message read to the Trash once it is
	// imported, except invalid ones.
	DeleteProcessed bool `json:"delete_processed,omitempty"`
}

type gmailState struct {
	LabelID string `json:"label_id"`
	// HistoryID is where the next incremental sync starts.
	HistoryID string `json:"history_id"`
	// Listing is set while the initial listing of the label is in progress;
	// PageToken is its next page.
	Listing   bool   `json:"listing,omitempty"`
	PageToken string `json:"page_token,omitempty"`
}

func init() {
	oauthProviders[KindGmail] = func(o OAuthOptions) *OAuthProvider {
		if !o.Google.configured() {
			return nil
		}
		return &OAuthProvider{
			Client: o.Google,
			Endpoint: oauth2.Endpoint{
				AuthURL:   "https://accounts.google.com/o/oauth2/v2/auth",
				TokenURL:  "https://oauth2.googleapis.com/token",
				AuthStyle: oauth2.AuthStyleInParams,
			},
			Scopes: func(json.RawMessage) []string { return []string{"https://www.googleapis.com/auth/gmail.modify"} },
			// A refresh token is issued only with offline access, and again
			// on a reconnect only when consent is asked.
			AuthParams: []oauth2.AuthCodeOption{oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent")},
			Validate:   validateGmail,
			New: func(config json.RawMessage, client *http.Client) (Connector, error) {
				return newGmail(config, client, gmailBaseURL)
			},
		}
	}
}

func parseGmail(config json.RawMessage) (GmailConfig, error) {
	var cfg GmailConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return cfg, fmt.Errorf("invalid Gmail configuration: %w", err)
		}
	}
	cfg.Label = strings.TrimSpace(cfg.Label)
	cfg.MoveTo = strings.TrimSpace(cfg.MoveTo)
	if cfg.Label == "" {
		cfg.Label = "INBOX"
	}
	return cfg, nil
}

func validateGmail(config json.RawMessage) error {
	cfg, err := parseGmail(config)
	if err != nil {
		return err
	}
	if cfg.MoveTo != "" && strings.EqualFold(cfg.MoveTo, cfg.Label) {
		return apimsg.New("move_to_same_label", "move_to must differ from label")
	}
	return validateDeleteProcessed(cfg.DeleteProcessed, cfg.MarkRead, cfg.MoveTo, cfg.DeleteNonReports)
}

type gmailConnector struct {
	cfg    GmailConfig
	client *http.Client
	base   string
}

func newGmail(config json.RawMessage, client *http.Client, baseURL string) (*gmailConnector, error) {
	cfg, err := parseGmail(config)
	if err != nil {
		return nil, err
	}
	return &gmailConnector{cfg: cfg, client: client, base: baseURL}, nil
}

// gmailError is an error response of the Gmail API.
type gmailError struct {
	Status  int
	Reason  string
	Message string
}

func (e *gmailError) Error() string {
	return fmt.Sprintf("gmail: %s (%s, HTTP %d)", e.Message, e.Reason, e.Status)
}

func (e *gmailError) rateLimited() bool {
	return e.Status == http.StatusTooManyRequests || e.Status >= 500 ||
		e.Status == http.StatusForbidden && (e.Reason == "rateLimitExceeded" || e.Reason == "userRateLimitExceeded")
}

// do sends a request, retrying rate limited ones, and decodes the JSON
// response into out when it is not nil.
func (c *gmailConnector) do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.client.Do(req)
		if err != nil {
			return err
		}
		if resp.StatusCode < 300 {
			defer resp.Body.Close()
			if out == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				return nil
			}
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				return fmt.Errorf("gmail: decode %s: %w", path, err)
			}
			return nil
		}
		gerr := readGmailError(resp)
		if gerr.rateLimited() && attempt < gmailMaxRetries {
			if err := sleepCtx(ctx, retryAfter(resp.Header.Get("Retry-After"), attempt)); err != nil {
				return err
			}
			continue
		}
		return gerr
	}
}

func readGmailError(resp *http.Response) *gmailError {
	defer resp.Body.Close()
	var body struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body)
	e := &gmailError{Status: resp.StatusCode, Reason: body.Error.Status, Message: body.Error.Message}
	if len(body.Error.Errors) > 0 {
		e.Reason = body.Error.Errors[0].Reason
	}
	if e.Message == "" {
		e.Message = http.StatusText(resp.StatusCode)
	}
	return e
}

func isGmailStatus(err error, status int) bool {
	var ge *gmailError
	return errors.As(err, &ge) && ge.Status == status
}

type gmailLabel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// resolveLabel returns the id of a label given by name or id, creating it
// when create is set.
func (c *gmailConnector) resolveLabel(ctx context.Context, name string, create bool) (string, error) {
	var list struct {
		Labels []gmailLabel `json:"labels"`
	}
	if err := c.do(ctx, http.MethodGet, "/labels", nil, &list); err != nil {
		return "", fmt.Errorf("list labels: %w", err)
	}
	for _, l := range list.Labels {
		if l.ID == name || strings.EqualFold(l.Name, name) {
			return l.ID, nil
		}
	}
	if !create {
		return "", fmt.Errorf("label %q not found", name)
	}
	var l gmailLabel
	err := c.do(ctx, http.MethodPost, "/labels",
		map[string]string{"name": name, "labelListVisibility": "labelShow", "messageListVisibility": "show"}, &l)
	if err != nil {
		return "", fmt.Errorf("create label %q: %w", name, err)
	}
	return l.ID, nil
}

// Account returns the address of the signed-in Gmail account.
func (c *gmailConnector) Account(ctx context.Context) (string, error) {
	var profile struct {
		EmailAddress string `json:"emailAddress"`
	}
	if err := c.do(ctx, http.MethodGet, "/profile", nil, &profile); err != nil {
		return "", err
	}
	return profile.EmailAddress, nil
}

func (c *gmailConnector) Test(ctx context.Context) error {
	if _, err := c.resolveLabel(ctx, c.cfg.Label, false); err != nil {
		return err
	}
	if c.cfg.MoveTo != "" {
		if _, err := c.resolveLabel(ctx, c.cfg.MoveTo, true); err != nil {
			return err
		}
	}
	return nil
}

func (c *gmailConnector) Fetch(ctx context.Context, rawState json.RawMessage, handle Handler) (json.RawMessage, error) {
	var state gmailState
	if len(rawState) > 0 {
		_ = json.Unmarshal(rawState, &state)
	}
	save := func() json.RawMessage {
		b, _ := json.Marshal(state)
		return b
	}

	labelID, err := c.resolveLabel(ctx, c.cfg.Label, false)
	if err != nil {
		return save(), err
	}
	var moveTo string
	if c.cfg.MoveTo != "" {
		if moveTo, err = c.resolveLabel(ctx, c.cfg.MoveTo, true); err != nil {
			return save(), err
		}
	}
	if state.LabelID != labelID {
		// Another label: start over. Already ingested reports are
		// de-duplicated downstream.
		state = gmailState{LabelID: labelID}
	}
	process := func(id string) error { return c.process(ctx, id, labelID, moveTo, handle) }

	if state.HistoryID != "" && !state.Listing {
		err := c.syncHistory(ctx, &state, process)
		if !isGmailStatus(err, http.StatusNotFound) {
			return save(), err
		}
		// The history expired: list the whole label again.
		state = gmailState{LabelID: labelID}
	}
	if !state.Listing {
		// Changes made while listing are picked up from this point.
		var profile struct {
			HistoryID string `json:"historyId"`
		}
		if err := c.do(ctx, http.MethodGet, "/profile", nil, &profile); err != nil {
			return save(), fmt.Errorf("read profile: %w", err)
		}
		state.HistoryID, state.Listing, state.PageToken = profile.HistoryID, true, ""
	}
	for {
		q := url.Values{"labelIds": {labelID}, "maxResults": {fmt.Sprint(gmailPageSize)}}
		if state.PageToken != "" {
			q.Set("pageToken", state.PageToken)
		}
		var page struct {
			Messages []struct {
				ID string `json:"id"`
			} `json:"messages"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.do(ctx, http.MethodGet, "/messages?"+q.Encode(), nil, &page); err != nil {
			return save(), fmt.Errorf("list messages: %w", err)
		}
		for _, m := range page.Messages {
			if err := process(m.ID); err != nil {
				// The page is read again next time; handled messages are
				// de-duplicated.
				return save(), err
			}
		}
		if page.NextPageToken == "" {
			state.Listing, state.PageToken = false, ""
			return save(), nil
		}
		state.PageToken = page.NextPageToken
	}
}

// syncHistory processes the messages added to the label since the stored
// history id.
func (c *gmailConnector) syncHistory(ctx context.Context, state *gmailState, process func(string) error) error {
	type msgRef struct {
		ID       string   `json:"id"`
		LabelIDs []string `json:"labelIds"`
	}
	seen := map[string]bool{}
	pageToken := ""
	for {
		q := url.Values{"startHistoryId": {state.HistoryID}, "labelId": {state.LabelID},
			"historyTypes": {"messageAdded", "labelAdded"}}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var page struct {
			History []struct {
				MessagesAdded []struct {
					Message msgRef `json:"message"`
				} `json:"messagesAdded"`
				LabelsAdded []struct {
					Message  msgRef   `json:"message"`
					LabelIDs []string `json:"labelIds"`
				} `json:"labelsAdded"`
			} `json:"history"`
			HistoryID     string `json:"historyId"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.do(ctx, http.MethodGet, "/history?"+q.Encode(), nil, &page); err != nil {
			if isGmailStatus(err, http.StatusNotFound) {
				return err
			}
			return fmt.Errorf("list history: %w", err)
		}
		var ids []string
		for _, h := range page.History {
			for _, a := range h.MessagesAdded {
				if slices.Contains(a.Message.LabelIDs, state.LabelID) {
					ids = append(ids, a.Message.ID)
				}
			}
			for _, a := range h.LabelsAdded {
				if slices.Contains(a.LabelIDs, state.LabelID) {
					ids = append(ids, a.Message.ID)
				}
			}
		}
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			if err := process(id); err != nil {
				// The history is read again from the stored id next time.
				return err
			}
		}
		if page.NextPageToken == "" {
			if page.HistoryID != "" {
				state.HistoryID = page.HistoryID
			}
			return nil
		}
		pageToken = page.NextPageToken
	}
}

func (c *gmailConnector) process(ctx context.Context, id, labelID, moveTo string, handle Handler) error {
	path := "/messages/" + url.PathEscape(id)
	var msg struct {
		Raw      string   `json:"raw"`
		LabelIDs []string `json:"labelIds"`
	}
	err := c.do(ctx, http.MethodGet, path+"?format=raw", nil, &msg)
	if isGmailStatus(err, http.StatusNotFound) {
		// Deleted since it was listed.
		return nil
	}
	if err != nil {
		return fmt.Errorf("download message: %w", err)
	}
	if !slices.Contains(msg.LabelIDs, labelID) {
		// The label was removed again since the change was recorded.
		return nil
	}
	data, err := base64.URLEncoding.DecodeString(msg.Raw)
	if err != nil {
		if data, err = base64.RawURLEncoding.DecodeString(msg.Raw); err != nil {
			return fmt.Errorf("decode message %s: %w", id, err)
		}
	}
	res, err := handle(ctx, Message{ID: id, Data: data})
	if err != nil {
		return err
	}

	if deletes(res, c.cfg.DeleteProcessed, c.cfg.DeleteNonReports) {
		if err := c.do(ctx, http.MethodPost, path+"/trash", nil, nil); err != nil && !isGmailStatus(err, http.StatusNotFound) {
			return fmt.Errorf("trash message: %w", err)
		}
		return nil
	}
	add, remove := []string{}, []string{}
	if c.cfg.MarkRead {
		remove = append(remove, "UNREAD")
	}
	if res == ResultReport && moveTo != "" {
		add, remove = append(add, moveTo), append(remove, labelID)
	}
	if len(add)+len(remove) == 0 {
		return nil
	}
	err = c.do(ctx, http.MethodPost, path+"/modify", map[string][]string{"addLabelIds": add, "removeLabelIds": remove}, nil)
	if err != nil && !isGmailStatus(err, http.StatusNotFound) {
		return fmt.Errorf("label message: %w", err)
	}
	return nil
}
