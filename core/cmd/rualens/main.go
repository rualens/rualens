// Command rualens runs the RuaLens API, background worker and scheduler.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"

	"bytes"
	"github.com/rualens/rualens/core/internal/alerts"
	"github.com/rualens/rualens/core/internal/api"
	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/crypto"
	"github.com/rualens/rualens/core/internal/db"
	"github.com/rualens/rualens/core/internal/digest"
	"github.com/rualens/rualens/core/internal/enrich"
	"github.com/rualens/rualens/core/internal/ingest"
	"github.com/rualens/rualens/core/internal/instance"
	"github.com/rualens/rualens/core/internal/jobs"
	"github.com/rualens/rualens/core/internal/keyrotation"
	"github.com/rualens/rualens/core/internal/locale"
	"github.com/rualens/rualens/core/internal/notify"
	"github.com/rualens/rualens/core/internal/ratelimit"
	"github.com/rualens/rualens/core/internal/settings"
	"github.com/rualens/rualens/core/internal/sources"
	"github.com/rualens/rualens/core/internal/status"
	"github.com/rualens/rualens/core/internal/updates"
	"github.com/rualens/rualens/core/internal/version"
	"github.com/rualens/rualens/core/internal/zitadel"
)

const usage = `Usage: rualens <command>

Commands:
  api                 Serve the HTTP API
  worker              Process background jobs (fetching sources, enrichment)
  scheduler           Schedule periodic source fetches
  all                 Run api, worker and scheduler in one process
  migrate             Apply database migrations and exit
  bootstrap-zitadel   Provision the OIDC application in Zitadel and exit
  send-test-email     Send a test email to the given address and exit
  rotate-key          Reseal the stored credentials with RUALENS_NEW_ENCRYPTION_KEY
                      and exit (--dry-run only checks that they open)
  healthcheck         Probe the local API (for container health checks)
  version             Print the version

Configuration is read from RUALENS_* environment variables.`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	if cmd == "version" {
		fmt.Println(version.Version)
		return
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Println(usage)
		return
	}
	if cmd == "healthcheck" {
		os.Exit(healthcheck())
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	setupLogging(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cmd == "send-test-email" {
		if err := sendTestEmail(ctx, cfg, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if cmd == "rotate-key" {
		if err := rotateKey(ctx, cfg, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if err := run(ctx, cmd, cfg); err != nil {
		slog.Error("fatal", "command", cmd, "err", err)
		os.Exit(1)
	}
}

func setupLogging(cfg *config.Config) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler = slog.NewJSONHandler(os.Stderr, opts)
	if strings.EqualFold(cfg.LogFormat, "text") {
		h = slog.NewTextHandler(os.Stderr, opts)
	}
	slog.SetDefault(slog.New(h))
}

func run(ctx context.Context, cmd string, cfg *config.Config) error {
	runAPI, runWorker, runScheduler := false, false, false
	switch cmd {
	case "api":
		runAPI = true
	case "worker":
		runWorker = true
	case "scheduler":
		runScheduler = true
	case "all":
		runAPI, runWorker, runScheduler = true, true, true
	case "migrate", "bootstrap-zitadel":
	default:
		return fmt.Errorf("unknown command %q\n\n%s", cmd, usage)
	}

	pool, err := connectDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	switch cmd {
	case "migrate":
		return db.Migrate(ctx, pool)
	case "bootstrap-zitadel":
		return bootstrapZitadel(ctx, cfg, pool)
	}
	if cfg.AutoMigrate && runAPI {
		if err := db.Migrate(ctx, pool); err != nil {
			return err
		}
	}

	if err := cfg.RequireEncryptionKey(); err != nil && (runAPI || runWorker) {
		return err
	}
	var box *crypto.Box
	if len(cfg.EncryptionKey) > 0 {
		if box, err = crypto.NewBox(cfg.EncryptionKey); err != nil {
			return err
		}
	}

	redisOpt, err := jobs.RedisOpt(cfg.RedisURL)
	if err != nil {
		return err
	}
	// One store, so a change saved by the API applies at once to the email
	// this process sends.
	instanceSettings := instance.NewStore(pool, box, instance.Groups()...)
	if err := instanceSettings.CheckEnv(); err != nil {
		return err
	}
	mailer := notify.NewMailerFrom(instanceSettings.SMTPConfig)
	jobClient := jobs.NewClient(redisOpt, mailer.Enabled)
	defer jobClient.Close()
	ingestor := ingest.New(pool, jobClient)
	alertTypes := alerts.Builtin()
	sourceKinds := sources.NewRegistryFrom(cfg.PublicURL+"/api/v1/oauth/callback", instanceSettings.OAuthOptions)
	sourceKinds.SetIMAPAllowPrivate(cfg.IMAPAllowPrivate)

	g, ctx := errgroup.WithContext(ctx)
	if runAPI {
		if err := cfg.RequireOIDC(); err != nil {
			return err
		}
		httpClient, err := auth.HTTPClient(cfg.OIDC.Issuer, cfg.OIDC.InternalURL)
		if err != nil {
			return fmt.Errorf("oidc internal url: %w", err)
		}
		authn := auth.New(cfg.OIDC.Issuer, cfg.OIDC.ClientID, cfg.OIDC.Audiences, cfg.OIDC.TrustEmail, cfg.OIDC.GroupsClaim,
			httpClient, pool, settings.New(pool))
		srv := api.New(cfg, pool, authn, box, jobClient, ingestor, instanceSettings, notify.NewWebhookSender(cfg.WebhookAllowPrivate), alertTypes, sourceKinds)
		rdb, ok := redisOpt.MakeRedisClient().(redis.UniversalClient)
		if !ok {
			return errors.New("valkey: unexpected client type")
		}
		defer rdb.Close()
		srv.SetRateLimiter(ratelimit.New(rdb))
		g.Go(func() error { return srv.ListenAndServe(ctx) })
	}
	if runWorker {
		enricher, err := enrich.New(pool, cfg.GeoIPCountryDB, cfg.GeoIPASNDB)
		if err != nil {
			return err
		}
		defer enricher.Close()
		if err := enrich.Rematch(ctx, pool, settings.New(pool)); err != nil {
			slog.Warn("could not match source IPs to the provider catalog", "err", err)
		}
		engine := alerts.NewEngine(pool, alertTypes, jobClient, cfg.PublicURL, instanceSettings.LocaleFunc())
		w := jobs.NewWorker(pool, box, ingestor, enricher, mailer,
			notify.NewWebhookSender(cfg.WebhookAllowPrivate), engine, digest.NewMailer(pool, jobClient, cfg.PublicURL, instanceSettings.LocaleFunc()), sourceKinds)
		g.Go(func() error { return w.Run(ctx, redisOpt, cfg.WorkerConcurrency) })
	}
	if runScheduler {
		s := jobs.NewScheduler(pool, jobClient, cfg.SchedulerInterval, cfg.AlertInterval, cfg.DNSCheckInterval)
		// The instance keeps its audit events as long as new organizations do.
		s.InstanceAuditDays = func(ctx context.Context) (*int, error) {
			ret, err := instanceSettings.RetentionDefaults(ctx)
			return ret.AuditDays, err
		}
		if cfg.UpdateCheck {
			checker := updates.NewChecker(settings.New(pool), &http.Client{}, updates.FeedURL)
			notifier := updates.NewNotifier(pool, jobClient, mailer.Enabled,
				notify.NewRendererFrom(cfg.PublicURL, instanceSettings.LocaleFunc()),
				cfg.AdminEmail, cfg.SecurityNotifyEmails, version.Version)
			s.CheckUpdates = func(ctx context.Context) error {
				// The releases already found are emailed even when the feed
				// cannot be read.
				err := checker.Run(ctx)
				return errors.Join(err, notifier.Run(ctx))
			}
		}
		g.Go(func() error { return s.Run(ctx) })
	}
	// The status page tells which roles run from these heartbeats.
	var roles []string
	for role, on := range map[string]bool{status.RoleAPI: runAPI, status.RoleWorker: runWorker, status.RoleScheduler: runScheduler} {
		if on {
			roles = append(roles, role)
		}
	}
	g.Go(func() error { return status.Heartbeat(ctx, pool, roles...) })
	slog.Info("rualens started", "command", cmd, "version", version.Version)
	return g.Wait()
}

// zitadelIdPs lists the identity providers configured for the bundled
// Zitadel.
func zitadelIdPs(c config.IdPConfig) []zitadel.IdP {
	var idps []zitadel.IdP
	if c.GoogleClientID != "" {
		idps = append(idps, zitadel.IdP{Kind: zitadel.IdPGoogle, Name: "Google",
			ClientID: c.GoogleClientID, ClientSecret: c.GoogleClientSecret})
	}
	if c.EntraClientID != "" {
		idps = append(idps, zitadel.IdP{Kind: zitadel.IdPEntra, Name: "Microsoft",
			ClientID: c.EntraClientID, ClientSecret: c.EntraClientSecret, TenantID: c.EntraTenantID})
	}
	if c.OIDCClientID != "" {
		idps = append(idps, zitadel.IdP{Kind: zitadel.IdPOIDC, Name: c.OIDCName, Issuer: c.OIDCIssuer,
			ClientID: c.OIDCClientID, ClientSecret: c.OIDCClientSecret, Scopes: c.OIDCScopes})
	}
	return idps
}

// sendTestEmail sends an email synchronously to check the SMTP settings.
func sendTestEmail(ctx context.Context, cfg *config.Config, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: rualens send-test-email <address>")
	}
	if !cfg.SMTP.Enabled() {
		return errors.New("email is not configured: set RUALENS_SMTP_HOST and RUALENS_SMTP_FROM")
	}
	mailer := notify.NewMailer(cfg.SMTP)
	// The language of the environment, as the instance settings would
	// read it; the command does not open the database.
	lang, ok := locale.Match(os.Getenv("RUALENS_DEFAULT_LOCALE"))
	if !ok {
		lang = locale.Default
	}
	msg, err := notify.NewRenderer(cfg.PublicURL, lang).Render("test", "", args, nil)
	if err != nil {
		return err
	}
	if err := mailer.Send(ctx, msg); err != nil {
		return err
	}
	fmt.Println("test email sent to", args[0])
	return nil
}

// rotateKey reseals every stored credential, sealed with
// RUALENS_ENCRYPTION_KEY, with RUALENS_NEW_ENCRYPTION_KEY. The keys are read
// from the environment only, so they do not show in the process list.
func rotateKey(ctx context.Context, cfg *config.Config, args []string) error {
	dryRun := false
	for _, a := range args {
		if a != "--dry-run" {
			return errors.New("usage: rualens rotate-key [--dry-run]")
		}
		dryRun = true
	}
	if err := cfg.RequireEncryptionKey(); err != nil {
		return err
	}
	oldBox, err := crypto.NewBox(cfg.EncryptionKey)
	if err != nil {
		return err
	}
	newBox := oldBox
	if !dryRun {
		key, err := config.EncryptionKey("RUALENS_NEW_ENCRYPTION_KEY")
		if err != nil {
			return err
		}
		if key == nil {
			return errors.New("RUALENS_NEW_ENCRYPTION_KEY is required (generate one with: openssl rand -base64 32)")
		}
		if bytes.Equal(key, cfg.EncryptionKey) {
			return errors.New("RUALENS_NEW_ENCRYPTION_KEY is the current key")
		}
		if newBox, err = crypto.NewBox(key); err != nil {
			return err
		}
	}
	pool, err := connectDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	counts, err := keyrotation.Rotate(ctx, pool, oldBox, newBox, dryRun)
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	for _, c := range counts {
		fmt.Printf("%s: %d\n", c.Kind, c.Count)
	}
	if dryRun {
		fmt.Println("every value opens with the current key; nothing was changed")
	} else {
		fmt.Println("every value is sealed with the new key: set RUALENS_ENCRYPTION_KEY to it before starting RuaLens again")
	}
	return nil
}

// healthcheck probes the API on its configured port and returns an exit code.
func healthcheck() int {
	addr := os.Getenv("RUALENS_LISTEN_ADDR")
	if addr == "" {
		addr = ":8000"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/readyz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		fmt.Fprintln(os.Stderr, "unhealthy:", resp.Status)
		return 1
	}
	return 0
}

// connectDB retries for a while so containers can start in any order.
func connectDB(ctx context.Context, url string) (*pgxpool.Pool, error) {
	deadline := time.Now().Add(60 * time.Second)
	for {
		pool, err := db.Connect(ctx, url)
		if err == nil || time.Now().After(deadline) {
			return pool, err
		}
		slog.Warn("database not ready, retrying", "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func bootstrapZitadel(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool) error {
	if err := cfg.RequireOIDC(); err != nil {
		return err
	}
	patFile := os.Getenv("RUALENS_ZITADEL_PAT_FILE")
	if patFile == "" {
		return errors.New("RUALENS_ZITADEL_PAT_FILE is required")
	}
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	if err := cfg.IdPs.Validate(); err != nil {
		return err
	}
	httpClient, err := auth.HTTPClient(cfg.OIDC.Issuer, cfg.OIDC.InternalURL)
	if err != nil {
		return err
	}
	st := settings.New(pool)
	managed := map[string]string{}
	if v, err := st.Get(ctx, settings.KeyZitadelIdPs); err != nil {
		return err
	} else if v != "" {
		if err := json.Unmarshal([]byte(v), &managed); err != nil {
			return fmt.Errorf("settings %s: %w", settings.KeyZitadelIdPs, err)
		}
	}
	// Users recorded under an earlier issuer URL of this instance are moved
	// to the current one, or they would sign in as new users.
	known, err := auth.UsersOfOtherIssuers(ctx, pool, cfg.OIDC.Issuer)
	if err != nil {
		return err
	}
	var actions *zitadel.Actions
	if v, err := st.Get(ctx, settings.KeyZitadelActions); err != nil {
		return err
	} else if v != "" {
		actions = &zitadel.Actions{}
		if err := json.Unmarshal([]byte(v), actions); err != nil {
			return fmt.Errorf("settings %s: %w", settings.KeyZitadelActions, err)
		}
	}
	branding, err := st.Get(ctx, settings.KeyZitadelBranding)
	if err != nil {
		return err
	}
	policies, err := st.Get(ctx, settings.KeyZitadelPolicies)
	if err != nil {
		return err
	}
	res, err := zitadel.Bootstrap(ctx, zitadel.Options{
		Issuer:         cfg.OIDC.Issuer,
		Client:         httpClient,
		PATFile:        patFile,
		PublicURL:      cfg.PublicURL,
		Wait:           5 * time.Minute,
		IdPs:           zitadelIdPs(cfg.IdPs),
		ManagedIdPs:    managed,
		IdPOnly:        cfg.IdPs.Only,
		ActionsURL:     os.Getenv("RUALENS_ZITADEL_ACTIONS_URL"),
		ManagedActions: actions,
		KnownUsers:     known,
		Branding:       branding,
		Policies:       policies == "true",
	})
	// Providers no longer configured stay managed, so a later run can offer
	// them again without creating duplicates. They are recorded even on
	// failure, since some may have been created already.
	for kind, id := range res.IdPs {
		managed[kind] = id
	}
	ids, _ := json.Marshal(managed)
	if serr := st.Set(ctx, settings.KeyZitadelIdPs, string(ids)); serr != nil {
		return errors.Join(err, serr)
	}
	if res.Actions != nil {
		// The API verifies the requests of the targets with their keys.
		v, _ := json.Marshal(res.Actions)
		if serr := st.Set(ctx, settings.KeyZitadelActions, string(v)); serr != nil {
			return errors.Join(err, serr)
		}
	}
	if res.Branding != "" && res.Branding != branding {
		if serr := st.Set(ctx, settings.KeyZitadelBranding, res.Branding); serr != nil {
			return errors.Join(err, serr)
		}
	}
	if res.Policies && policies != "true" {
		if serr := st.Set(ctx, settings.KeyZitadelPolicies, "true"); serr != nil {
			return errors.Join(err, serr)
		}
	}
	if err != nil {
		return err
	}
	if err := auth.MoveToIssuer(ctx, pool, cfg.OIDC.Issuer, res.ConfirmedUsers); err != nil {
		return err
	}
	if err := st.Set(ctx, settings.KeyOIDCClientID, res.ClientID); err != nil {
		return err
	}
	if err := st.Set(ctx, settings.KeyOIDCProjectID, res.ProjectID); err != nil {
		return err
	}
	slog.Info("zitadel bootstrap complete", "project_id", res.ProjectID, "client_id", res.ClientID)
	return nil
}
