// Package jobs defines background tasks and the worker and scheduler that run
// them on top of a Redis-backed queue.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"

	"github.com/rualens/rualens/core/internal/notify"
)

const (
	TypeFetchSource = "source:fetch"
	TypeEnrichIPs   = "ip:enrich"
	TypeSendEmail   = "email:send"
	// TypeDeliverWebhook retries with exponential backoff (see retryDelay).
	TypeDeliverWebhook = "webhook:deliver"
	TypeEvaluateAlerts = "alerts:evaluate"
	TypeCheckDNS       = "dns:check"
	TypeSendDigest     = "digest:send"
	TypePurgeRetention = "retention:purge"
	TypeRedactForensic = "forensic:redact"

	queueDefault = "default"
	queueLow     = "low"

	enrichChunk = 500

	webhookMaxRetry = 8
)

type fetchSourcePayload struct {
	SourceID uuid.UUID `json:"source_id"`
}

type webhookPayload struct {
	ChannelID uuid.UUID `json:"channel_id"`
	EventType string    `json:"event_type"`
	// Body is the encoded event, delivered unchanged on every attempt.
	Body json.RawMessage `json:"body"`
}

type orgPayload struct {
	OrgID uuid.UUID `json:"org_id"`
}

type domainPayload struct {
	DomainID uuid.UUID `json:"domain_id"`
}

type digestPayload struct {
	OrgID uuid.UUID `json:"org_id"`
	// Week is the Monday the digest starts on, as YYYY-MM-DD.
	Week string `json:"week"`
}

type enrichPayload struct {
	IPs []netip.Addr `json:"ips"`
}

// Client enqueues tasks.
type Client struct {
	c   *asynq.Client
	opt asynq.RedisConnOpt
	// email reports whether email is configured; nil when it never is.
	email func(context.Context) (bool, error)
}

// RedisOpt parses a redis:// URL into asynq connection options.
func RedisOpt(url string) (asynq.RedisConnOpt, error) {
	opt, err := asynq.ParseRedisURI(url)
	if err != nil {
		return nil, fmt.Errorf("jobs: parse redis url: %w", err)
	}
	return opt, nil
}

// NewClient returns a client. When email reports false, EnqueueEmail drops
// messages, so callers need not check whether SMTP is configured.
func NewClient(opt asynq.RedisConnOpt, email func(context.Context) (bool, error)) *Client {
	return &Client{c: asynq.NewClient(opt), opt: opt, email: email}
}

// Queue is the state of a task queue.
type Queue struct {
	Name      string `json:"name"`
	Pending   int    `json:"pending"`
	Active    int    `json:"active"`
	Scheduled int    `json:"scheduled"`
	// Retry counts the tasks waiting to be tried again after a failure.
	Retry int `json:"retry"`
	// Archived counts the tasks that failed for good.
	Archived       int  `json:"archived"`
	ProcessedToday int  `json:"processed_today"`
	FailedToday    int  `json:"failed_today"`
	Paused         bool `json:"paused"`
}

// Queues returns the state of the task queues.
func (c *Client) Queues(context.Context) ([]Queue, error) {
	in := asynq.NewInspector(c.opt)
	defer in.Close()
	known, err := in.Queues()
	if err != nil {
		return nil, fmt.Errorf("jobs: queues: %w", err)
	}
	out := []Queue{}
	for _, name := range []string{queueDefault, queueLow} {
		if !slices.Contains(known, name) {
			// A queue exists once a task was queued in it.
			out = append(out, Queue{Name: name})
			continue
		}
		q, err := in.GetQueueInfo(name)
		if err != nil {
			return nil, fmt.Errorf("jobs: queue %s: %w", name, err)
		}
		out = append(out, Queue{Name: name, Pending: q.Pending, Active: q.Active, Scheduled: q.Scheduled,
			Retry: q.Retry, Archived: q.Archived, ProcessedToday: q.Processed, FailedToday: q.Failed, Paused: q.Paused})
	}
	return out, nil
}

func (c *Client) Close() error { return c.c.Close() }

// EnqueueFetch schedules a fetch of the given source. Concurrent requests for
// the same source are collapsed while one is pending or running.
func (c *Client) EnqueueFetch(ctx context.Context, sourceID uuid.UUID) error {
	payload, _ := json.Marshal(fetchSourcePayload{SourceID: sourceID})
	_, err := c.c.EnqueueContext(ctx, asynq.NewTask(TypeFetchSource, payload),
		asynq.Queue(queueDefault),
		asynq.Unique(time.Hour),
		asynq.MaxRetry(3),
		asynq.Timeout(30*time.Minute),
	)
	if err != nil && !errors.Is(err, asynq.ErrDuplicateTask) {
		return fmt.Errorf("jobs: enqueue fetch: %w", err)
	}
	return nil
}

// EnqueueEnrich schedules enrichment of source IPs.
func (c *Client) EnqueueEnrich(ctx context.Context, ips []netip.Addr) error {
	for start := 0; start < len(ips); start += enrichChunk {
		chunk := ips[start:min(start+enrichChunk, len(ips))]
		payload, _ := json.Marshal(enrichPayload{IPs: chunk})
		if _, err := c.c.EnqueueContext(ctx, asynq.NewTask(TypeEnrichIPs, payload),
			asynq.Queue(queueLow),
			asynq.MaxRetry(5),
			asynq.Timeout(10*time.Minute),
		); err != nil {
			return fmt.Errorf("jobs: enqueue enrich: %w", err)
		}
	}
	return nil
}

// EnqueueEmail schedules delivery of msg. It is a no-op when email is not
// configured.
func (c *Client) EnqueueEmail(ctx context.Context, msg notify.Message) error {
	if c.email == nil {
		return nil
	}
	if ok, err := c.email(ctx); err != nil {
		return err
	} else if !ok {
		return nil
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("jobs: encode email: %w", err)
	}
	if _, err := c.c.EnqueueContext(ctx, asynq.NewTask(TypeSendEmail, payload),
		asynq.Queue(queueDefault),
		asynq.MaxRetry(10),
		asynq.Timeout(2*time.Minute),
	); err != nil {
		return fmt.Errorf("jobs: enqueue email: %w", err)
	}
	return nil
}

// EnqueueWebhook schedules delivery of an event built with notify.NewEvent to
// a webhook channel.
func (c *Client) EnqueueWebhook(ctx context.Context, channelID uuid.UUID, eventType string, body []byte) error {
	payload, err := json.Marshal(webhookPayload{ChannelID: channelID, EventType: eventType, Body: body})
	if err != nil {
		return fmt.Errorf("jobs: encode webhook: %w", err)
	}
	if _, err := c.c.EnqueueContext(ctx, asynq.NewTask(TypeDeliverWebhook, payload),
		asynq.Queue(queueDefault),
		asynq.MaxRetry(webhookMaxRetry),
		asynq.Timeout(time.Minute),
	); err != nil {
		return fmt.Errorf("jobs: enqueue webhook: %w", err)
	}
	return nil
}

// EnqueueEvaluateAlerts schedules an evaluation of an organization's alert
// rules. Requests for the same organization are collapsed while one is
// pending or running.
func (c *Client) EnqueueEvaluateAlerts(ctx context.Context, orgID uuid.UUID) error {
	payload, _ := json.Marshal(orgPayload{OrgID: orgID})
	_, err := c.c.EnqueueContext(ctx, asynq.NewTask(TypeEvaluateAlerts, payload),
		asynq.Queue(queueDefault),
		asynq.Unique(time.Hour),
		asynq.MaxRetry(3),
		asynq.Timeout(10*time.Minute),
	)
	if err != nil && !errors.Is(err, asynq.ErrDuplicateTask) {
		return fmt.Errorf("jobs: enqueue alert evaluation: %w", err)
	}
	return nil
}

// EnqueuePurgeRetention schedules the deletion of an organization's expired data.
func (c *Client) EnqueuePurgeRetention(ctx context.Context, orgID uuid.UUID) error {
	payload, _ := json.Marshal(orgPayload{OrgID: orgID})
	_, err := c.c.EnqueueContext(ctx, asynq.NewTask(TypePurgeRetention, payload),
		asynq.Queue(queueLow),
		asynq.Unique(time.Hour),
		asynq.MaxRetry(3),
		asynq.Timeout(30*time.Minute),
	)
	if err != nil && !errors.Is(err, asynq.ErrDuplicateTask) {
		return fmt.Errorf("jobs: enqueue retention purge: %w", err)
	}
	return nil
}

// EnqueueRedactForensic schedules the redaction of the failure reports an
// organization stored before it turned redaction on.
func (c *Client) EnqueueRedactForensic(ctx context.Context, orgID uuid.UUID) error {
	payload, _ := json.Marshal(orgPayload{OrgID: orgID})
	_, err := c.c.EnqueueContext(ctx, asynq.NewTask(TypeRedactForensic, payload),
		asynq.Queue(queueLow),
		asynq.Unique(time.Hour),
		asynq.MaxRetry(5),
		asynq.Timeout(30*time.Minute),
	)
	if err != nil && !errors.Is(err, asynq.ErrDuplicateTask) {
		return fmt.Errorf("jobs: enqueue forensic redaction: %w", err)
	}
	return nil
}

// EnqueueCheckDNS schedules a check of a domain's tracked DNS records.
func (c *Client) EnqueueCheckDNS(ctx context.Context, domainID uuid.UUID) error {
	payload, _ := json.Marshal(domainPayload{DomainID: domainID})
	_, err := c.c.EnqueueContext(ctx, asynq.NewTask(TypeCheckDNS, payload),
		asynq.Queue(queueLow),
		asynq.Unique(time.Hour),
		asynq.MaxRetry(2),
		asynq.Timeout(2*time.Minute),
	)
	if err != nil && !errors.Is(err, asynq.ErrDuplicateTask) {
		return fmt.Errorf("jobs: enqueue dns check: %w", err)
	}
	return nil
}

// EnqueueDigest schedules the weekly digest of an organization for the week
// starting on the Monday week.
func (c *Client) EnqueueDigest(ctx context.Context, orgID uuid.UUID, week time.Time) error {
	payload, _ := json.Marshal(digestPayload{OrgID: orgID, Week: week.Format(time.DateOnly)})
	if _, err := c.c.EnqueueContext(ctx, asynq.NewTask(TypeSendDigest, payload),
		asynq.Queue(queueLow),
		asynq.MaxRetry(5),
		asynq.Timeout(5*time.Minute),
	); err != nil {
		return fmt.Errorf("jobs: enqueue digest: %w", err)
	}
	return nil
}
