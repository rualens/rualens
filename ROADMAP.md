# Roadmap

This is the high-level direction of RuaLens. Individual tasks and bugs are tracked in [GitHub issues](https://github.com/rualens/rualens/issues); open one if you want to discuss or pick up an item.

## v0.1 — Foundation

- [x] Aggregate and failure report parsing
- [x] IMAP ingestion and file upload
- [x] Organizations, roles and OIDC sign-in
- [x] Dashboard, report explorer and DNS checks
- [x] Docker Compose deployment

## v0.2 — Alerts and notifications

- [x] Email (SMTP) and webhook notification channels
- [x] Invitation emails
- [x] Alerts for new unauthorized senders, pass rate drops, missing reports and DNS record changes
- [x] Weekly digest

## v0.3 — Integrations

- [x] Gmail API connector (OAuth)
- [x] Microsoft 365 connector via Microsoft Graph (OAuth)
- [x] Sign-in with external identity providers (Entra ID, Keycloak, Google, generic OIDC), directly or through the bundled Zitadel
- [x] Role mapping from identity provider groups

## v0.4 — Path to p=reject

- [x] Sender inventory with known provider detection and approved senders
- [x] Plain-language explanations of failures with suggested DNS fixes
- [x] Failure classification into spoofing, forwarding and misconfiguration
- [x] SPF analysis with lookup count and include tree
- [x] DNS record change history
- [x] DKIM, MTA-STS and BIMI checks
- [x] External report destination (`_report._dmarc`) checks
- [x] Guided policy rollout from none to quarantine to reject

## v0.5 — Operations

- [x] Configurable data retention
- [x] Redaction of personal data in failure reports
- [x] CSV export
- [x] API tokens
- [x] Audit log
- [x] SMTP TLS reporting (TLS-RPT) ingestion

## v0.6 — Polish

- [x] Visual redesign
- [x] Mobile-friendly layout
- [x] Translations

## v0.7 — Documentation and demo

- [x] Documentation site at docs.rualens.app
- [x] Demo mode with sample data
- [x] API reference (OpenAPI)
- [x] Deployment, upgrade and backup guides
- [x] Configuration and environment variable reference
- [x] User guide

## v0.8 — Instance administration

- [x] Instance administrator role
- [x] Instance settings in the app (SMTP, mailbox connector apps, organization creation and defaults), with environment variables taking precedence
- [x] Version display and notification of new releases
- [x] System status page
- [x] Sign-in pages and Zitadel emails in the RuaLens style

## v0.9 — DNS automation

- [x] DNS provider connections: Cloudflare, Route 53, the major clouds, managed DNS services, hosting providers, registrars and self-hosted DNS servers
- [x] Suggested fixes and policy rollout steps applied through the DNS provider
- [x] Bulk domain onboarding with report arrival checks

## v0.10 — Domain insights and notifications

- [x] Parked domain and subdomain policy checks
- [x] DKIM key rotation tracking
- [x] DNS changes and policy steps on the dashboard charts
- [x] Slack, Microsoft Teams and Discord notification channels

## v0.11 — Security hardening and update notifications

- [x] Content-Security-Policy, HSTS and safer report downloads
- [x] Rate limits on connection tests, syncs, DNS checks and uploads
- [x] Hourly update check from the RuaLens website, with the severity of security releases
- [x] Security update emails to chosen instance administrators
- [x] API messages translated in the app
- [x] Containers without capabilities and with read-only file systems
- [x] Signed release images with build provenance
- [x] Encryption key rotation
- [x] Lockout and password policies in the bundled Zitadel
- [x] Alert rules split into DMARC data and system, with an API token expiry alert

## v0.12 — Installation

- [x] Signed bundle of the deploy folder with each release
- [x] Install script that needs no clone of the repository
- [x] Check of existing installations and running stacks
- [x] Backups and restores with the install script

## v0.13 — DNS record editors

- [ ] Editors for the DMARC, SPF, DKIM, TLS-RPT, MTA-STS and BIMI records through the DNS provider
- [ ] Restore of earlier record values from the DNS history
- [ ] SPF and DKIM records offered when approving a sender
- [ ] Null MX of parked domains applied through the DNS provider

## v1.0 — Stable

- [ ] Stable API and database upgrade guarantees

## Later

- [ ] Lightweight single-container mode (SQLite, local accounts)
- [ ] Hosted (SaaS) edition
  - Dedicated `rua=` report addresses, with no mailbox to set up
  - Verified Google and Microsoft OAuth apps for one-click mailbox connectors
  - Included GeoIP and ASN data
  - Continuously updated known sender catalog
  - Managed backups, upgrades and notification delivery
  - Multi-client management for MSPs and consultants: cross-organization overview and scheduled per-organization reports
