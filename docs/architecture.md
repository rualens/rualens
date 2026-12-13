# Architecture

## Components

| Component | Technology | Role |
|---|---|---|
| `core` | Go | API, background worker, scheduler, migrations, Zitadel bootstrap |
| `web` | React, TypeScript, Vite | Single-page web UI |
| `login` | Next.js | Sign-in pages, a fork of Zitadel's login restyled like the web UI |
| PostgreSQL | 17 | All application data |
| Valkey | Redis-compatible | Job queue ([asynq](https://github.com/hibiken/asynq)) |
| Zitadel | OIDC provider | Users, login, MFA, SSO |
| Caddy | Reverse proxy | Routing and automatic HTTPS |

The `core` binary runs in one of several modes, so each part can be scaled on its own:

- `rualens api` serves the REST API under `/api/v1`, described by the OpenAPI document at `/api/v1/openapi.yaml`.
- `rualens worker` processes jobs: fetching sources and enriching IP addresses. Run more replicas to process more mailboxes in parallel.
- `rualens scheduler` enqueues a fetch for every source whose poll interval has elapsed. Due sources are claimed with `SELECT … FOR UPDATE SKIP LOCKED`, so running more than one scheduler is safe.
- `rualens all` runs the three together, which is convenient for small installations.

## Ingestion pipeline

1. **Fetch.** The worker takes a lease on the source (`sources.running_since`), so a source is never processed twice at the same time, and decrypts its credentials.
2. **Collect.** The IMAP connector reads messages with a UID above the last processed one (`sources.state`), and optionally moves them to another folder. If UIDVALIDITY changes, it starts over; duplicates are discarded later.
3. **Extract.** `dmarc.Extract` walks the MIME structure and any gzip and zip archives (with size and nesting limits) and returns aggregate XML documents, ARF failure reports and SMTP TLS reports (RFC 8460 JSON, usually `application/tlsrpt+gzip`).
4. **Parse.** Aggregate reports are normalized: lower-cased domains, validated IPs and canonical dispositions. Both the RFC 7489 and the namespaced DMARCbis schemas are accepted. TLS reports are parsed by `dmarc.ParseTLSReport`, which accepts the variants big senders produce (a single MX host as a string, counts as strings).
5. **Store.** In a single transaction:
   - the domain is upserted;
   - the report is inserted, and de-duplicated on `(org, reporter, report_id, policy domain)`;
   - records are bulk-loaded with `COPY`;
   - the `daily_stats` rollup is incremented.

   The original XML is kept, gzip-compressed, for download.
6. **Enrich.** New source IPs are queued for reverse DNS and GeoIP/ASN lookups. Results are cached for 30 days in `ip_info`, which is shared across tenants because it only holds public information.

### Domains and sources

`internal/links` tells which source receives the reports of each domain, so the UI can flag domains whose reports reach no connected mailbox. A domain is linked to a source when:

- reports of the domain arrived from the source in the last 30 days (`aggregate_reports.source_id`);
- an address in the `rua` tag of the domain's DMARC record, as of the last DNS check, is the source's mailbox. A `+tag` in the local part is ignored. The mailbox is the IMAP user name when it is an address, the Microsoft 365 shared mailbox, or otherwise the account address the worker asks Gmail or Microsoft Graph for after a successful fetch (`sources.mailbox_address`);
- the domain is in the source's manual list (`source_domains`), for addresses that reach the mailbox through an alias or a forward. A domain linked by hand that received no reports from the source recently carries a warning to check the forward.

The sources API returns each source's linked domains with the reasons and its manual list (`manual_domain_ids`, which create and update accept); the domains API returns the linked sources.

## Data model

```
organizations ─┬─ memberships ── users
               ├─ invitations
               ├─ domains ─┬─ aggregate_reports ── aggregate_records
               │           ├─ forensic_reports
               │           ├─ daily_stats
               │           └─ dns_snapshots
               ├─ sources
               ├─ notification_channels
               ├─ alert_rules ── alert_rule_channels
               └─ alerts
instance_admins ── users
instance_settings (settings every organization shares)
ip_info  (shared cache)
settings (application key/value)
```

Dashboards read only from `daily_stats`, which has one row per organization, domain, day (UTC), source IP, disposition, alignment result, whether DKIM and SPF passed for any domain, and the policy override reason. The last two tell apart the likely causes of failures: misconfiguration, forwarding or spoofing. Because it does not grow with the number of reporters or reports, queries stay fast as volume grows. The full records remain available for drill-down.

## TLS reports

SMTP TLS reports (RFC 8460) tell whether senders could deliver mail to a domain's MX hosts over TLS. Ingest stores each report in `tls_reports`, with its policies (`tls_policies`) and failure details (`tls_failures`), deduplicated on `(org, reporter, report_id)`. The report belongs to the domain of its first MTA-STS or no-policy-found policy, created if needed as for DMARC reports.

In the same transaction, `tls_daily_stats` is incremented by day, domain, policy type, result and receiving MX host: successes as `success`, failures by result type, and failures the reporter counted without details as `unspecified`. `/stats/tls` reads only that rollup; `/tls-reports` lists and shows the reports themselves.

## Alerts

`internal/alerts` runs one evaluator per alert type. Each evaluator returns the subjects currently firing for an organization (a domain, a source, an IP…) given the thresholds of the organization's rule.

- The scheduler claims organizations whose `alerts_next_at` has passed, every `RUALENS_ALERT_INTERVAL`, and queues an evaluation for each.
- The engine diffs the firing subjects with the open alerts: new subjects open an alert, missing ones resolve theirs. A partial unique index allows one open alert per type and subject, so concurrent runs cannot open duplicates. A subject that fires again after resolving opens a new alert.
- Channels of the rule are notified when an alert opens and when it resolves, never while it stays open. `alerts.notified_state` records the last state notified; a change is claimed before it is queued and released if queuing fails, so the next run retries it without sending it twice. Once queued, `alerts.notifications` records the state, the time and the names of the channels, for the alert's timeline; the link in each notification opens the alert.
- DNS record changes come from `dns_snapshots`: the scheduler queues a check of each domain every `RUALENS_DNS_CHECK_INTERVAL`, and the worker stores each tracked record (listed in `alerts.dnsRecords`; DMARC and SPF, plus records with a name such as DKIM selectors) when it differs from the previous snapshot of the same type and name. `/domains/{domainID}/dns/history` lists the changes. Lookup errors other than a missing record store nothing.
- `token_expiry` fires for an API token that is not revoked and expires within the rule's days, and stays open once it has expired, so it is notified once; it resolves when the token is revoked. Tokens that had expired before the organization had the rule do not fire. The UI lists it with `source_failure` in the system section of the rules page (`alertGroups` in `ui/src/lib/alerts.ts`), the other types in the DMARC data section.
- Every organization gets a default rule per alert type, disabled. Rules nobody edited are enabled when the organization's first channel is created, and notify that channel. Alerts of a disabled rule resolve without notification. When an evaluator fails, its open alerts are left as they are.

## Data retention

Each organization sets how long it keeps aggregate and TLS reports (by the end of the period they cover), failure reports (by arrival), original payloads, the `daily_stats` and `tls_daily_stats` rollups and audit events; unset keeps data forever. New organizations start from the `retention` instance settings (or the `RUALENS_RETENTION_*_DAYS` variables), a year for every kind unless configured. The original payload can go before the parsed report, which then keeps a NULL `raw`, and `/reports/{reportID}/raw` answers 410 Gone. Dropping reports leaves `daily_stats` untouched, so charts and trends keep their history unless the rollup has its own limit.

The scheduler claims organizations with any limit set once a day through `retention_next_at` and queues a `retention:purge` task. The worker deletes expired rows in batches of 1000, so a purge never holds long locks. Saving the settings makes the next purge due at once.

## API description

`core/internal/api/openapi.yaml` is an OpenAPI 3.1 description of the API, written by hand, embedded in the binary and served at `GET /api/v1/openapi.yaml`. Tests keep it in step with the router: `TestOpenAPIRoutes` walks the routes and fails when one is missing from the document or the document lists one that does not exist, `TestOpenAPIRoles` runs the `requireUser` and `requireRole` middlewares of each route and checks the security schemes and `x-rualens-min-role` the document gives, and `TestOpenAPIValid` validates the document and its schemas. A change to a route, its body or its response updates the document too, as it updates `ui/src/lib/types.ts`.

Errors say what went wrong in English in `message`. Those a person can cause also carry `key` and `params`: the UI shows the text of `apiError.<key>` from its catalogs (`ui/src/lib/apiMessage.ts`), with the field a message names translated too, and falls back to `message` for a key it does not know, so an older UI keeps working with a newer API. `TestCatalog` in `internal/apimsg` reads every key in the code and fails when the English or Italian catalog misses it or a placeholder. Texts from third parties, such as a provider's own error, stay as they come. The labels and help texts of the DNS provider fields are translated under `dnsField.<kind>.<key>`, checked against the code by `TestCatalog` in `internal/dnsprovider`.

## Audit log

`audit_events` records who changed what in each organization: the actor (a user, or an API token and its name), the action such as `domain.create`, the target, the client IP and details. The `audited` middleware wraps every org-scoped route: after a mutating request succeeds, it records the action that `auditActions` maps to the route, so a new route without an action fails `TestAuditCoverage`. The target is the id of a created object or the last URL parameter, and the details hold the URL parameters and the JSON body. `audit.Sanitize` redacts values whose key names a password, secret, token or credential, and reduces URLs to their scheme and host, since webhook URLs often carry a secret. Creating an organization, accepting or declining an invitation and connecting an OAuth source record their events in their own handlers.

Events are written after the change succeeds, not in its transaction; a failure to record one is logged. Admins and owners read the log at `/audit-log`. Events are kept a year by default (the organization's retention, from the `audit_days` instance setting when it was created), purged with the other data.

## Failure report redaction

Failure reports carry the addresses, subject and headers of real messages. With `forensic_redaction` on, the default for new organizations, ingest applies `dmarc.Redact` before storing a report: the local part of every address becomes `redacted`, display names, the subject and the body go, and of the original headers only `From` and the authentication and routing ones (`Authentication-Results`, `ARC-Authentication-Results`, `DKIM-Signature`, `Received-SPF`, `Received`) stay. The stored payload is a new ARF message holding only the redacted fields, which `ParseForensic` reads back. Deduplication still uses the hash of the original.

Ingest reads the setting with a share lock on the organization row, so turning redaction on waits for reports being stored. It then queues a `forensic:redact` task that redacts the reports stored before, in batches. Turning it off applies to new reports only.

## Weekly digest

`internal/digest` sends a summary of the previous week (Monday to Sunday, UTC) to the email channels whose config has `"digest": true`, in the channel's `language`: volume, DMARC pass rate and its trend against the week before, the IPs with the most failing messages, and open alerts.

The scheduler queues the digests on Mondays from 08:00 UTC, catching up for 24 hours if it was down. Each organization's digest is claimed in `digest_runs` before it is queued, so several schedulers send it once.

## Authentication and multi-tenancy

- The web UI signs in with OIDC authorization code + PKCE and calls the API with the access token.
- The API validates the token as a JWT against the issuer's JWKS. The audience must be the client id or project id that `bootstrap-zitadel` wrote to `settings`, or a value listed in `RUALENS_OIDC_AUDIENCES`.
- Users are provisioned just-in-time from the `userinfo` endpoint.
- Tenancy lives in RuaLens, not in the IdP. Organizations, roles (`owner`, `admin`, `viewer`) and invitations are stored in PostgreSQL. Every query is scoped by `org_id`, after a membership check in the `orgAccess` middleware. This keeps RuaLens independent of the IdP: any OIDC provider that issues JWT access tokens works.
- Instance administrators manage what every organization shares. The user whose verified email is `RUALENS_ADMIN_EMAIL` is always one; the others are in `instance_admins`, added by an administrator. The `instanceAccess` middleware gates `/api/v1/instance`, and `TestOpenAPIRoles` checks that the document marks those operations `x-rualens-instance-admin`. Their changes go to the audit log without an organization (`org_id` NULL), kept as long as the `audit_days` of the `retention` instance settings says.
- Invitations are matched by email and require `email_verified`. They carry no token: when SMTP is configured, the invitee gets an email asking them to sign in with the invited address, where the invitation is shown.
- `bootstrap-zitadel` sets the lockout and password complexity policies of the bundled Zitadel once: a user is locked after 10 failed passwords or 10 failed one-time codes, until an administrator unlocks the user in the Zitadel console or the password is reset, and passwords need at least 12 characters with an uppercase and a lowercase letter, a number and a symbol. It sets each policy only when it still has Zitadel's defaults, and records in `settings` (`zitadel.policies`) that it did, so later runs leave changes made in the console (Default settings, Lockout and Password complexity) alone.

## Instance settings

`internal/instance` holds the settings every organization of the instance shares, in groups such as `smtp`. A group lists its fields, each with the environment variable that sets it, and the variables, `Lock`, any of which makes the whole group come from the environment: then the API shows it as `locked` and refuses changes. Variables that deployments always pass with a default, such as `RUALENS_SMTP_TLS`, are never the lock. Otherwise the values are those an instance administrator saved in `instance_settings`, one row per group, with the secret fields sealed together and bound to the group's name. `Store.Get` returns the effective values with defaults filled in, cached for 30 seconds, so the api and worker pick up a change without a restart. `/api/v1/instance/settings/{group}` reads, changes and resets a group. `Store.CheckEnv` validates the variables of locked groups at startup, so a wrong value stops the process as configuration errors do.

`internal/updates` tells instance administrators about new releases. The scheduler reads the releases the website publishes at `https://www.rualens.app/releases/v1.json` when the answer stored in `settings` (`updates.releases`) is an hour old, so several schedulers share one check; it sends the stored ETag and Last-Modified (the website sends only the latter), so an unchanged file is not downloaded again, and a failure waits an hour. The request names the product only, and `RUALENS_UPDATE_CHECK=false` turns it off. The file is trusted only as far as needed: its size is bounded, only `https` links to the RuaLens sites, releases and advisories are kept, texts are plain text, and unknown fields are ignored. `/api/v1/instance/update` returns the releases newer than the running version and the highest severity of their security fixes. After each check the scheduler emails the instance administrators who chose to (`instance_admins.security_emails`, and for the `RUALENS_ADMIN_EMAIL` administrator the `instance.admin_email.security_emails` setting, on by default), or those of `RUALENS_SECURITY_NOTIFY_EMAILS` when set, about the security releases newer than the running version; `updates.notified`, locked while emails are queued, lists those already emailed, so each is emailed once by any number of schedulers. Without an SMTP server nothing is sent or marked.

Every process records its roles in `heartbeats` every 30 seconds (`internal/status`), and forgets processes stopped for a day. `/api/v1/instance/status` reports a role down when none of its processes was seen for 2 minutes, along with the asynq queues, the schema version from goose and the sources of every organization.

Each process builds one `Store`, so the API and the email it sends see the same values. `notify.Mailer` reads the `smtp` group for every message: without a host, `Send` returns `ErrDisabled`, the job client queues no email and the worker drops what was queued before. Likewise `sources.NewRegistryFrom` reads the `google` and `microsoft` groups whenever it needs an OAuth client, so the connector kinds follow the saved apps.

## Secrets

- Source credentials and webhook signing secrets are encrypted with AES-256-GCM using `RUALENS_ENCRYPTION_KEY`. Each ciphertext is bound to the id of its source or notification channel through the additional data, so it cannot be copied to another one; the secrets of instance settings are sealed the same way and bound to the name of their group.
- `rualens rotate-key` reseals every sealed value with the key in `RUALENS_NEW_ENCRYPTION_KEY`, in one transaction that locks the tables against writes; when a value does not open with `RUALENS_ENCRYPTION_KEY`, nothing changes. `--dry-run` only checks that every value opens. The columns it reseals are listed in `internal/keyrotation`, and its test fails when a `bytea` column is neither listed there nor known to hold no sealed value. To rotate the key: stop the api, worker and scheduler; run `docker compose run --rm --no-deps -e RUALENS_NEW_ENCRYPTION_KEY=<new key> api rotate-key`; set `RUALENS_ENCRYPTION_KEY` to the new key in `.env`; start the stack again.
- The API never returns credentials.

## Container hardening

In `deploy/compose.yml` the RuaLens containers (`api`, `worker`, `scheduler`, `bootstrap`, `ui` and `zitadel-login`) run with `cap_drop: [ALL]`, `no-new-privileges` and a read-only root file system, through the `x-hardened` anchor. They write only to these tmpfs mounts and to their volumes, such as the GeoIP databases:

| Container | tmpfs |
|---|---|
| `api`, `worker`, `scheduler`, `bootstrap` | `/tmp` |
| `ui` | `/data`, `/config` (Caddy's state; it only serves files) |
| `zitadel-login` | `/tmp`, `/app/apps/login/.next/cache` |

The bundled third-party images (`proxy`, `postgres`, `valkey`, `zitadel-api`) get only `no-new-privileges`. A customized Compose file that runs the RuaLens images with these settings needs the same tmpfs paths; a new path a container writes to needs one too.
