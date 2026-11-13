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

- [ ] Gmail API connector (OAuth)
- [x] Microsoft 365 connector via Microsoft Graph (OAuth)
- [ ] Sign-in with external identity providers (Entra ID, Keycloak, Google, generic OIDC), directly or through the bundled Zitadel
- [ ] Role mapping from identity provider groups

## v0.4 — Path to p=reject

- [ ] Sender inventory with known provider detection and approved senders
- [ ] Plain-language explanations of failures with suggested DNS fixes
- [ ] Failure classification into spoofing, forwarding and misconfiguration
- [ ] SPF analysis with lookup count and include tree
- [ ] DNS record change history
- [ ] DKIM, MTA-STS and BIMI checks
- [ ] External report destination (`_report._dmarc`) checks
- [ ] Guided policy rollout from none to quarantine to reject

## v0.5 — Operations

- [ ] Configurable data retention
- [ ] Redaction of personal data in failure reports
- [ ] CSV export
- [ ] API tokens
- [ ] Audit log
- [ ] SMTP TLS reporting (TLS-RPT) ingestion

## v0.6 — Polish

- [ ] Visual redesign
- [ ] Mobile-friendly layout
- [ ] Translations

## v0.7 — Documentation and demo

- [ ] Documentation site at docs.rualens.com
- [ ] Demo mode with sample data
- [ ] API reference (OpenAPI)
- [ ] Deployment, upgrade and backup guides
- [ ] Configuration and environment variable reference
- [ ] User guide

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
