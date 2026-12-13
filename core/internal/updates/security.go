package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/notify"
)

// AdminEmailSecurityKey is the settings key that holds "false" when the
// administrator of RUALENS_ADMIN_EMAIL, who receives security emails by
// default, chose not to. The other administrators choose in instance_admins.
const AdminEmailSecurityKey = "instance.admin_email.security_emails"

// notifiedKey holds the versions of the security releases already emailed,
// as a JSON array.
const notifiedKey = "updates.notified"

// notifyEvery is how often the notifier looks for security releases to
// email; the feed itself is read every hour.
const notifyEvery = 5 * time.Minute

// Querier runs queries; *pgxpool.Pool and pgx.Tx implement it.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// AdminEmailSecurity reports whether the administrator of
// RUALENS_ADMIN_EMAIL chose to receive security emails, as they do until
// they turn them off.
func AdminEmailSecurity(ctx context.Context, db Querier) (bool, error) {
	return adminEmailSecurity(ctx, db, AdminEmailSecurityKey)
}

func adminEmailSecurity(ctx context.Context, db Querier, key string) (bool, error) {
	var v string
	err := db.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, key).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	return v != "false", err
}

// Recipient is an instance administrator who receives security emails.
type Recipient struct {
	Email string
	// Lang is their language, empty when they chose none.
	Lang string
}

// admin is an instance administrator and whether they chose the security
// emails.
type admin struct {
	email  string
	chosen bool
}

// recipients returns the instance administrators who receive security
// emails. env, the addresses of RUALENS_SECURITY_NOTIFY_EMAILS, decides
// when set; addresses in it that are not those of an administrator are
// ignored with a warning. Otherwise the administrators chose in the app;
// adminKey holds the choice of adminEmail.
func recipients(ctx context.Context, db Querier, adminEmail string, env []string, adminKey string) ([]Recipient, error) {
	var admins []admin
	if adminEmail != "" {
		on, err := adminEmailSecurity(ctx, db, adminKey)
		if err != nil {
			return nil, err
		}
		admins = append(admins, admin{adminEmail, on})
	}
	rows, err := db.Query(ctx, `
		SELECT u.email::text, bool_or(a.security_emails)
		FROM instance_admins a JOIN users u ON u.id = a.user_id
		WHERE u.email_verified AND u.email <> ''
		GROUP BY u.email ORDER BY u.email`)
	if err != nil {
		return nil, err
	}
	table, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (admin, error) {
		var a admin
		return a, row.Scan(&a.email, &a.chosen)
	})
	if err != nil {
		return nil, err
	}
	out := []Recipient{}
	for _, e := range pick(append(admins, table...), env) {
		r := Recipient{Email: e}
		err := db.QueryRow(ctx, `SELECT locale FROM users WHERE email = $1 AND locale IS NOT NULL
			ORDER BY email_verified DESC, created_at LIMIT 1`, e).Scan(&r.Lang)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// pick returns the addresses of the administrators who receive the security
// emails: those of env when it is set, else those who chose them. An
// address is listed once, whatever its case.
func pick(list []admin, env []string) []string {
	var admins []admin
	for _, a := range list {
		i := slices.IndexFunc(admins, func(b admin) bool { return strings.EqualFold(a.email, b.email) })
		if i < 0 {
			admins = append(admins, a)
		} else {
			admins[i].chosen = admins[i].chosen || a.chosen
		}
	}
	emails := []string{}
	if len(env) > 0 {
		for _, e := range env {
			i := slices.IndexFunc(admins, func(b admin) bool { return strings.EqualFold(e, b.email) })
			if i < 0 {
				slog.Warn("RUALENS_SECURITY_NOTIFY_EMAILS names an address that is not an instance administrator's; it receives no email", "email", e)
				continue
			}
			if !slices.ContainsFunc(emails, func(x string) bool { return strings.EqualFold(x, e) }) {
				emails = append(emails, admins[i].email)
			}
		}
		return emails
	}
	for _, a := range admins {
		if a.chosen {
			emails = append(emails, a.email)
		}
	}
	return emails
}

// EmailQueue queues outgoing email; jobs.Client implements it.
type EmailQueue interface {
	EnqueueEmail(ctx context.Context, msg notify.Message) error
}

// SecurityEmail is the data of the security_update email.
type SecurityEmail struct {
	Current string
	// Latest is the newest release.
	Latest   string
	Severity string
	// Releases are the security releases not emailed before, newest first.
	Releases []Release
	// UpgradeURL is the upgrade guide.
	UpgradeURL string
}

// UpgradeGuideURL is the upgrade guide on the documentation site.
const UpgradeGuideURL = "https://docs.rualens.app/upgrade/"

// Notifier emails the chosen instance administrators about the security
// releases newer than the running version, once per release.
type Notifier struct {
	db         *pgxpool.Pool
	queue      EmailQueue
	email      func(context.Context) (bool, error)
	renderer   *notify.Renderer
	adminEmail string
	env        []string
	current    string
	// The settings keys, other than the constants in tests.
	releasesKey, notifiedKey, adminKey string

	mu   sync.Mutex
	last time.Time
}

// NewNotifier returns a notifier for the running version current. email
// reports whether outgoing email is configured: until it is, nothing is
// sent and the releases wait.
func NewNotifier(db *pgxpool.Pool, queue EmailQueue, email func(context.Context) (bool, error),
	renderer *notify.Renderer, adminEmail string, env []string, current string) *Notifier {
	return &Notifier{db: db, queue: queue, email: email, renderer: renderer,
		adminEmail: adminEmail, env: env, current: current,
		releasesKey: settingsKey, notifiedKey: notifiedKey, adminKey: AdminEmailSecurityKey}
}

// Run emails the recipients about the security releases found since the
// last email, at most every few minutes. Several schedulers may run it: the
// list of emailed releases is locked while one of them sends.
func (n *Notifier) Run(ctx context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if time.Since(n.last) < notifyEvery {
		return nil
	}
	if err := n.run(ctx); err != nil {
		return err
	}
	n.last = time.Now()
	return nil
}

func (n *Notifier) run(ctx context.Context) error {
	var raw string
	err := n.db.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, n.releasesKey).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var st State
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return fmt.Errorf("updates: stored releases: %w", err)
	}
	available, _ := Available(n.current, st.Releases)
	if !slices.ContainsFunc(available, func(r Release) bool { return r.Severity != nil }) {
		return nil
	}
	if ok, err := n.email(ctx); err != nil || !ok {
		return err
	}

	tx, err := n.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, '[]') ON CONFLICT (key) DO NOTHING`,
		n.notifiedKey); err != nil {
		return err
	}
	var notifiedRaw string
	if err := tx.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1 FOR UPDATE`, n.notifiedKey).
		Scan(&notifiedRaw); err != nil {
		return err
	}
	var notified []string
	if err := json.Unmarshal([]byte(notifiedRaw), &notified); err != nil {
		notified = nil
	}
	var fresh []Release
	for _, r := range available {
		if r.Severity != nil && !slices.Contains(notified, r.Version) {
			fresh = append(fresh, r)
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	recipients, err := recipients(ctx, tx, n.adminEmail, n.env, n.adminKey)
	if err != nil {
		return err
	}
	// Release builds carry their version without the v of the feed.
	data := SecurityEmail{Current: "v" + strings.TrimPrefix(n.current, "v"), Latest: available[0].Version, Releases: fresh, UpgradeURL: UpgradeGuideURL}
	var sev *string
	for _, r := range fresh {
		sev = highest(sev, *r.Severity)
	}
	data.Severity = *sev
	// Every recipient gets their own email, in their language, without
	// seeing the others.
	for _, r := range recipients {
		msg, err := n.renderer.Render("security_update", r.Lang, []string{r.Email}, data)
		if err != nil {
			return err
		}
		if err := n.queue.EnqueueEmail(ctx, msg); err != nil {
			return err
		}
	}
	// Only the releases still newer than the running version are kept.
	keep := []string{}
	for _, r := range available {
		if r.Severity != nil {
			keep = append(keep, r.Version)
		}
	}
	b, err := json.Marshal(keep)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE settings SET value = $2, updated_at = now() WHERE key = $1`,
		n.notifiedKey, string(b)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	slog.Info("emailed the instance administrators about security releases",
		"releases", len(fresh), "recipients", len(recipients))
	return nil
}

// Level is the highest severity of the release's security fixes, empty
// without any.
func (r Release) Level() string {
	if r.Severity == nil {
		return ""
	}
	return *r.Severity
}
