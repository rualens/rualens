package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/safehttp"
	"github.com/rualens/rualens/core/internal/version"
)

// EventVersion is the version of the webhook payload format. It changes only
// when the format changes incompatibly.
const EventVersion = 1

// Event types.
const (
	EventTest = "test"
)

const (
	webhookTimeout     = 15 * time.Second
	webhookMaxResponse = 64 << 10
)

// Event is the JSON body of a webhook delivery. Data depends on Type.
type Event struct {
	Version   int             `json:"version"`
	ID        uuid.UUID       `json:"id"`
	Type      string          `json:"type"`
	CreatedAt time.Time       `json:"created_at"`
	Org       EventOrg        `json:"org"`
	Data      json.RawMessage `json:"data"`
}

type EventOrg struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// NewEvent builds an event and encodes it. The encoded body is what gets
// signed and delivered, unchanged across retries.
func NewEvent(typ string, org EventOrg, data any) ([]byte, error) {
	d, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("notify: encode event data: %w", err)
	}
	return json.Marshal(Event{
		Version:   EventVersion,
		ID:        uuid.New(),
		Type:      typ,
		CreatedAt: time.Now().UTC().Truncate(time.Second),
		Org:       org,
		Data:      d,
	})
}

// Sign returns the X-RuaLens-Signature value for body sent at timestamp: the
// hex-encoded HMAC-SHA256 of "<timestamp>.<body>" keyed with the secret.
func Sign(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// WebhookError is a delivery that reached the receiver but was not accepted.
type WebhookError struct {
	Status int
}

func (e *WebhookError) Error() string {
	return fmt.Sprintf("webhook receiver replied %d %s", e.Status, http.StatusText(e.Status))
}

// Permanent reports whether retrying the delivery is pointless: redirects,
// which are not followed, and client errors other than timeouts and rate
// limiting.
func (e *WebhookError) Permanent() bool {
	switch e.Status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return false
	}
	return e.Status >= 300 && e.Status < 500
}

// ErrBlockedAddress is returned when a webhook URL resolves to a private,
// loopback or link-local address and those are not allowed.
var ErrBlockedAddress = safehttp.ErrBlockedAddress

// IsPermanentWebhookError reports whether err is a delivery failure that
// retrying cannot fix.
func IsPermanentWebhookError(err error) bool {
	var we *WebhookError
	if errors.As(err, &we) {
		return we.Permanent()
	}
	return errors.Is(err, ErrBlockedAddress)
}

// WebhookSender delivers signed events over HTTP.
type WebhookSender struct {
	client *http.Client
}

// NewWebhookSender returns a sender. Unless allowPrivate is set, connections
// to non-public addresses are refused (see safehttp.Transport).
func NewWebhookSender(allowPrivate bool) *WebhookSender {
	transport := safehttp.Transport(allowPrivate, webhookTimeout)
	return &WebhookSender{client: &http.Client{
		Transport: transport,
		Timeout:   webhookTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// Send posts body to url, signed with secret.
func (s *WebhookSender) Send(ctx context.Context, url, secret, eventType string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify: webhook request: %w", err)
	}
	ts := time.Now().Unix()
	req.Header.Set("X-RuaLens-Event", eventType)
	req.Header.Set("X-RuaLens-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-RuaLens-Signature", Sign(secret, ts, body))
	return s.do(req)
}

// Post posts body to the incoming webhook of a chat channel, which needs no
// signature: its URL is the secret.
func (s *WebhookSender) Post(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify: webhook request: %w", err)
	}
	return s.do(req)
}

func (s *WebhookSender) do(req *http.Request) error {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "RuaLens/"+version.Version)
	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return ErrBlockedAddress
		}
		// The URL of a chat channel is its secret: keep it out of errors,
		// which are logged and shown on the channel.
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("notify: webhook delivery: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, webhookMaxResponse))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &WebhookError{Status: resp.StatusCode}
	}
	return nil
}
