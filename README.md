<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/rualens-horizontal-dark.svg">
    <img src="docs/brand/rualens-horizontal.svg" alt="RuaLens" height="56">
  </picture>
</h1>

**See who sends email as your domains, and get to `p=reject` without breaking legitimate mail.**

RuaLens is an open-source DMARC report analyzer you host yourself. It reads the reports that Gmail, Microsoft,
Yahoo and other receivers send about your domains, and turns them into clear answers: which services send as you,
which of them fail and why, and what to fix in DNS.

[![Release](https://img.shields.io/github/v/release/rualens/rualens)](https://github.com/rualens/rualens/releases)
[![CI](https://github.com/rualens/rualens/actions/workflows/ci.yml/badge.svg)](https://github.com/rualens/rualens/actions/workflows/ci.yml)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)

[**Try the demo**](https://demo.rualens.app) · [Documentation](https://docs.rualens.app) · [Website](https://www.rualens.app)

![The RuaLens dashboard: open alerts, message volume and DMARC, DKIM and SPF pass rates](docs/screenshots/dashboard.png)

## What it does

**See who sends mail as you**
- Collects DMARC aggregate and failure reports and SMTP TLS reports from IMAP, Gmail or Microsoft 365 mailboxes,
  or from files you upload.
- Groups sending servers into senders, such as Google Workspace, SendGrid or your own servers, with their volume,
  pass rate and DKIM and SPF results.
- Tells spoofing, forwarding and misconfiguration apart, and explains each failure in plain language.

**Get to `p=reject` safely**
- Approve your legitimate senders, then follow a guided rollout from `none` to `quarantine` to `reject` that tells
  you when a domain is ready for the next step and what blocks it.
- Checks DMARC, SPF (with its lookup tree), DKIM, MTA-STS, TLS-RPT and BIMI records, suggests the corrected record,
  and keeps a history of every DNS change.

**Know when something breaks**
- Alerts for new failing senders, pass rate drops, missing reports, DNS changes and TLS failures.
- Notifications by email or webhook, and a weekly digest.

**Run it your way**
- Self-hosted with Docker Compose: your reports stay on your servers.
- Organizations with owner, admin and viewer roles. Single sign-on through the bundled Zitadel or your own identity
  provider (Entra ID, Keycloak, Google, any OIDC), with roles mapped from groups.
- REST API with tokens and an OpenAPI specification, CSV export, audit log, data retention and redaction of
  personal data.
- Available in English and Italian.

## Quick start

You need Linux or macOS with Docker and Compose 2.24.4 or later, `curl` and `openssl`. No clone of the repository
is needed:

```sh
curl -fsSLO https://github.com/rualens/rualens/releases/latest/download/install.sh
sh install.sh --local
```

`install.sh` downloads the deploy files of the latest release, verifies their signature and the images', writes
`.env` with random secrets and starts RuaLens. Open <http://localhost:8080> and sign in with the credentials it
prints. Without `--local` it asks for the URLs, certificates and sign-in of a server; `sh install.sh --help` lists
its options, and [SECURITY.md](SECURITY.md) shows how to verify the script itself.

The [quick start guide](https://docs.rualens.app/getting-started/quick-start/) takes you from there to your first
report. To run RuaLens on a server with HTTPS, follow the [installation guide](https://docs.rualens.app/install/).

## Contributing

Bug reports, ideas and pull requests are welcome: read [CONTRIBUTING.md](CONTRIBUTING.md) first, and see the
[roadmap](ROADMAP.md) for what is planned. The
[architecture](docs/architecture.md) and [development](docs/development.md) notes explain how the code is organized
and how to run it from source. To report a vulnerability, follow [SECURITY.md](SECURITY.md).

## License

RuaLens is licensed under the [AGPL-3.0](LICENSE). Its OpenAPI specification
([`openapi.yaml`](core/internal/api/openapi.yaml)) is licensed under [MIT-0](LICENSE-OPENAPI), so you can generate
API clients and integrations from it freely. The sign-in pages in [`login/`](login), a fork of Zitadel's login, are
licensed under the [MIT License](login/LICENSE) like the code they come from.
