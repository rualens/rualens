package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/alerts"
	"github.com/rualens/rualens/core/internal/crypto"
	"github.com/rualens/rualens/core/internal/digest"
	"github.com/rualens/rualens/core/internal/dnscheck"
	"github.com/rualens/rualens/core/internal/enrich"
	"github.com/rualens/rualens/core/internal/ingest"
	"github.com/rualens/rualens/core/internal/notify"
	"github.com/rualens/rualens/core/internal/privacy"
	"github.com/rualens/rualens/core/internal/retention"
	"github.com/rualens/rualens/core/internal/sources"
)

// leaseTimeout bounds how long a crashed worker can block a source.
const leaseTimeout = 45 * time.Minute

type Worker struct {
	db       *pgxpool.Pool
	box      *crypto.Box
	ingestor *ingest.Ingestor
	enricher *enrich.Enricher
	// mailer sends through the SMTP server of the instance settings.
	mailer   *notify.Mailer
	webhooks *notify.WebhookSender
	alerts   *alerts.Engine
	digests  *digest.Mailer
	resolver dnscheck.Resolver
	sources  *sources.Registry
}

func NewWorker(db *pgxpool.Pool, box *crypto.Box, ingestor *ingest.Ingestor, enricher *enrich.Enricher,
	mailer *notify.Mailer, webhooks *notify.WebhookSender, alerts *alerts.Engine, digests *digest.Mailer,
	reg *sources.Registry) *Worker {
	return &Worker{db: db, box: box, ingestor: ingestor, enricher: enricher, mailer: mailer, webhooks: webhooks,
		alerts: alerts, digests: digests, resolver: net.DefaultResolver, sources: reg}
}

// Run processes tasks until ctx is cancelled.
func (w *Worker) Run(ctx context.Context, opt asynq.RedisConnOpt, concurrency int) error {
	srv := asynq.NewServer(opt, asynq.Config{
		Concurrency:     concurrency,
		Queues:          map[string]int{queueDefault: 6, queueLow: 2},
		ShutdownTimeout: 30 * time.Second,
		Logger:          asynqLogger{},
		RetryDelayFunc:  retryDelay,
		ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, task *asynq.Task, err error) {
			slog.Error("task failed", "type", task.Type(), "err", err)
		}),
	})
	mux := asynq.NewServeMux()
	mux.HandleFunc(TypeFetchSource, w.handleFetch)
	mux.HandleFunc(TypeEnrichIPs, w.handleEnrich)
	mux.HandleFunc(TypeSendEmail, w.handleSendEmail)
	mux.HandleFunc(TypeDeliverWebhook, w.handleDeliverWebhook)
	mux.HandleFunc(TypeEvaluateAlerts, w.handleEvaluateAlerts)
	mux.HandleFunc(TypeCheckDNS, w.handleCheckDNS)
	mux.HandleFunc(TypeSendDigest, w.handleSendDigest)
	mux.HandleFunc(TypePurgeRetention, w.handlePurgeRetention)
	mux.HandleFunc(TypeRedactForensic, w.handleRedactForensic)

	if err := srv.Start(mux); err != nil {
		return fmt.Errorf("jobs: start worker: %w", err)
	}
	<-ctx.Done()
	srv.Shutdown()
	return nil
}

func (w *Worker) handleEnrich(ctx context.Context, t *asynq.Task) error {
	var p enrichPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	return w.enricher.Enrich(ctx, p.IPs)
}

func (w *Worker) handleSendEmail(ctx context.Context, t *asynq.Task) error {
	var msg notify.Message
	if err := json.Unmarshal(t.Payload(), &msg); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	if err := w.mailer.Send(ctx, msg); errors.Is(err, notify.ErrDisabled) {
		slog.Warn("email is not configured; dropping message", "subject", msg.Subject)
		return nil
	} else if err != nil {
		if notify.IsPermanent(err) {
			return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
		}
		return err
	}
	slog.Info("email sent", "subject", msg.Subject, "recipients", len(msg.To))
	return nil
}

// retryDelay backs off webhook deliveries exponentially; other tasks keep
// asynq's default.
func retryDelay(n int, err error, t *asynq.Task) time.Duration {
	if t.Type() == TypeDeliverWebhook {
		return webhookRetryDelay(n)
	}
	return asynq.DefaultRetryDelayFunc(n, err, t)
}

// webhookRetryDelay is 30s before the first retry, doubling up to 1h, with up
// to 10% jitter so failed deliveries to one receiver do not retry in lockstep.
func webhookRetryDelay(n int) time.Duration {
	d := min(30*time.Second<<min(n, 7), time.Hour)
	return d + rand.N(d/10)
}

func (w *Worker) handleDeliverWebhook(ctx context.Context, t *asynq.Task) error {
	var p webhookPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	err := w.DeliverWebhook(ctx, p.ChannelID, p.EventType, p.Body)
	if err != nil && notify.IsPermanentWebhookError(err) {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	return err
}

// DeliverWebhook sends one delivery attempt to a webhook or chat channel and
// records its outcome on the channel. body is signed for a webhook and
// posted as is to the incoming webhook of a chat channel.
func (w *Worker) DeliverWebhook(ctx context.Context, channelID uuid.UUID, eventType string, body []byte) error {
	var (
		kind      string
		config    json.RawMessage
		encrypted []byte
	)
	err := w.db.QueryRow(ctx, `SELECT kind, config, secret FROM notification_channels
		WHERE id = $1 AND kind IN ('webhook', 'slack', 'teams', 'discord')`,
		channelID).Scan(&kind, &config, &encrypted)
	if errors.Is(err, pgx.ErrNoRows) {
		slog.Info("webhook channel deleted; dropping delivery", "channel", channelID, "event", eventType)
		return nil
	}
	if err != nil {
		return fmt.Errorf("jobs: load channel: %w", err)
	}
	secret, err := w.box.Open(encrypted, channelID[:])
	if err != nil {
		return fmt.Errorf("%w: decrypt channel secret: %v", asynq.SkipRetry, err)
	}
	var sendErr error
	if notify.IsChat(kind) {
		url, err := notify.ChatTarget(secret)
		if err != nil {
			return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
		}
		sendErr = w.webhooks.Post(ctx, url, body)
	} else {
		url, signingSecret, err := notify.WebhookTarget(config, secret)
		if err != nil {
			return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
		}
		sendErr = w.webhooks.Send(ctx, url, signingSecret, eventType, body)
	}
	status, lastErr := "ok", ""
	if sendErr != nil {
		status, lastErr = "error", sendErr.Error()
	}
	// Use a fresh context: the outcome must be saved even when ctx was cancelled.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := w.db.Exec(saveCtx, `
		UPDATE notification_channels
		SET last_delivery_at = now(), last_delivery_status = $2, last_delivery_error = $3
		WHERE id = $1`, channelID, status, lastErr); err != nil {
		return fmt.Errorf("jobs: save delivery outcome: %w", err)
	}
	if sendErr != nil {
		return sendErr
	}
	slog.Info("webhook delivered", "channel", channelID, "event", eventType)
	return nil
}

func (w *Worker) handleEvaluateAlerts(ctx context.Context, t *asynq.Task) error {
	var p orgPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	return w.alerts.Evaluate(ctx, p.OrgID)
}

func (w *Worker) handleCheckDNS(ctx context.Context, t *asynq.Task) error {
	var p domainPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	return alerts.CheckDNS(ctx, w.db, w.resolver, p.DomainID)
}

func (w *Worker) handlePurgeRetention(ctx context.Context, t *asynq.Task) error {
	var p orgPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	res, err := retention.Purge(ctx, w.db, p.OrgID)
	if errors.Is(err, retention.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if res != (retention.Result{}) {
		slog.Info("purged expired data", "org", p.OrgID, "aggregate_reports", res.AggregateReports,
			"forensic_reports", res.ForensicReports, "raw_payloads", res.RawPayloads, "stats_rows", res.StatsRows,
			"audit_events", res.AuditEvents)
	}
	return nil
}

func (w *Worker) handleRedactForensic(ctx context.Context, t *asynq.Task) error {
	var p orgPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	n, err := privacy.RedactStored(ctx, w.db, p.OrgID)
	if n > 0 {
		slog.Info("redacted stored failure reports", "org", p.OrgID, "count", n)
	}
	return err
}

func (w *Worker) handleSendDigest(ctx context.Context, t *asynq.Task) error {
	var p digestPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	week, err := time.Parse(time.DateOnly, p.Week)
	if err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	return w.digests.Send(ctx, p.OrgID, week)
}

func (w *Worker) handleFetch(ctx context.Context, t *asynq.Task) error {
	var p fetchSourcePayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	return w.FetchSource(ctx, p.SourceID)
}

type sourceRow struct {
	orgID   uuid.UUID
	kind    string
	config  json.RawMessage
	secret  []byte
	state   json.RawMessage
	address string
}

// FetchSource collects and ingests new messages from a source.
func (w *Worker) FetchSource(ctx context.Context, sourceID uuid.UUID) error {
	var src sourceRow
	// Take a lease so the same source is never processed concurrently.
	err := w.db.QueryRow(ctx, `
		UPDATE sources SET running_since = now()
		WHERE id = $1 AND enabled
		  AND (running_since IS NULL OR running_since < now() - make_interval(secs => $2))
		RETURNING org_id, kind, config, secret, state, mailbox_address`, sourceID, leaseTimeout.Seconds(),
	).Scan(&src.orgID, &src.kind, &src.config, &src.secret, &src.state, &src.address)
	if errors.Is(err, pgx.ErrNoRows) {
		slog.Info("source busy, disabled or deleted; skipping", "source", sourceID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("jobs: lease source: %w", err)
	}

	log := slog.With("source", sourceID, "org", src.orgID, "kind", src.kind)
	stats := map[string]int{}
	newState, newSecret, address, runErr := w.fetch(ctx, sourceID, src, func(ctx context.Context, msg sources.Message) (sources.Result, error) {
		outcomes, err := w.ingestor.Ingest(ctx, src.orgID, &sourceID, "message "+msg.ID, msg.Data)
		if err != nil {
			return sources.ResultInvalid, err
		}
		for _, o := range outcomes {
			stats[o.Status]++
		}
		return messageResult(outcomes), nil
	})

	status, lastErr := "ok", ""
	if runErr != nil {
		status, lastErr = "error", runErr.Error()
		log.Warn("source fetch failed", "err", runErr)
	} else {
		log.Info("source fetched", "imported", stats[ingest.StatusImported],
			"duplicate", stats[ingest.StatusDuplicate], "invalid", stats[ingest.StatusInvalid])
	}
	// Use a fresh context: progress must be saved even when ctx was cancelled.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	// A rotated secret replaces the one the fetch started with, unless the
	// source was reconnected meanwhile.
	if _, err := w.db.Exec(saveCtx, `
		UPDATE sources SET running_since = NULL, last_run_at = now(), last_status = $2, last_error = $3,
			last_success_at = CASE WHEN $2 = 'ok' THEN now() ELSE last_success_at END,
			state = COALESCE($4, state),
			secret = CASE WHEN $5::bytea IS NOT NULL AND secret = $6 THEN $5 ELSE secret END,
			needs_reconnect = $7,
			mailbox_address = CASE WHEN $8 <> '' THEN $8 ELSE mailbox_address END
		WHERE id = $1`, sourceID, status, lastErr, newState, newSecret, src.secret,
		errors.Is(runErr, sources.ErrReconnect), address); err != nil {
		return fmt.Errorf("jobs: save source state: %w", err)
	}
	// Connector errors (bad credentials, unreachable host) are reported on the
	// source and retried at the next poll rather than by the queue.
	return nil
}

// messageResult classifies a message by the outcomes of its reports.
func messageResult(outcomes []ingest.Outcome) sources.Result {
	result := sources.ResultNoReport
	for _, o := range outcomes {
		switch {
		case o.Status == ingest.StatusImported || o.Status == ingest.StatusDuplicate:
			return sources.ResultReport
		case !o.NoReport:
			result = sources.ResultInvalid
		}
	}
	return result
}

// fetch runs the connector and returns the new state and, when the
// connector rotated its credentials, the new sealed secret.
// fetch runs the connector and returns its new state, its rotated secret,
// and the address of its mailbox when it was unknown and could be found.
func (w *Worker) fetch(ctx context.Context, sourceID uuid.UUID, src sourceRow, handle sources.Handler) (json.RawMessage, []byte, string, error) {
	var secret []byte
	if len(src.secret) > 0 {
		var err error
		if secret, err = w.box.Open(src.secret, sourceID[:]); err != nil {
			return nil, nil, "", fmt.Errorf("decrypt credentials: %w", err)
		}
	}
	conn, err := w.sources.New(ctx, src.kind, src.config, secret)
	if err != nil {
		return nil, nil, "", err
	}
	state, err := conn.Fetch(ctx, src.state, handle)
	var address string
	if a, ok := conn.(sources.Addresser); ok && err == nil && src.address == "" &&
		sources.ConfigAddress(src.kind, src.config) == "" {
		// Only used to link domains to the source: a failure is not the
		// fetch's.
		if address, err = a.Address(ctx); err != nil {
			slog.Warn("cannot read the mailbox address", "source", sourceID, "err", err)
			err = nil
		}
	}
	sealed, sealErr := SealUpdatedSecret(w.box, sourceID, conn)
	if sealErr != nil && err == nil {
		err = sealErr
	}
	return state, sealed, address, err
}

// SealUpdatedSecret returns the sealed secret a connector rotated while it
// ran, or nil when it did not.
func SealUpdatedSecret(box *crypto.Box, sourceID uuid.UUID, conn sources.Connector) ([]byte, error) {
	u, ok := conn.(sources.SecretUpdater)
	if !ok {
		return nil, nil
	}
	secret := u.UpdatedSecret()
	if secret == nil {
		return nil, nil
	}
	sealed, err := box.Seal(secret, sourceID[:])
	if err != nil {
		return nil, fmt.Errorf("seal credentials: %w", err)
	}
	return sealed, nil
}

// asynqLogger routes asynq logs to slog.
type asynqLogger struct{}

func (asynqLogger) Debug(args ...any) { slog.Debug(fmt.Sprint(args...)) }
func (asynqLogger) Info(args ...any)  { slog.Info(fmt.Sprint(args...)) }
func (asynqLogger) Warn(args ...any)  { slog.Warn(fmt.Sprint(args...)) }
func (asynqLogger) Error(args ...any) { slog.Error(fmt.Sprint(args...)) }
func (asynqLogger) Fatal(args ...any) { slog.Error(fmt.Sprint(args...)) }
