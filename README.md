<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/rualens-horizontal-dark.svg">
    <img src="docs/brand/rualens-horizontal.svg" alt="RuaLens" height="56">
  </picture>
</h1>

[Website](https://www.rualens.app) · [Try the demo](https://demo.rualens.app) · [Documentation](https://docs.rualens.app)

**Open-source DMARC report analysis.** RuaLens collects the DMARC aggregate (RUA) and failure (RUF) reports that mailbox providers send about your domains, and turns them into dashboards that show who is sending mail as you, whether it passes SPF and DKIM, and what receivers do with the mail that fails.

> Status: early development (v0.1). Expect breaking changes until v1.0. See the [roadmap](ROADMAP.md) for what comes next.

## Features

- **Report ingestion** from IMAP mailboxes (Gmail and Microsoft 365 work over IMAP; native API connectors are planned), or by uploading files.
- **Parsing** of RFC 7489 and DMARCbis aggregate reports, and RFC 6591 failure reports, from raw XML, `.gz`/`.zip` archives or whole emails.
- **Dashboard** with DMARC, DKIM and SPF pass rates over time, message volume, top sending sources and per-domain compliance.
- **Report explorer** with every record, the authentication results and the policy applied by the receiver.
- **Source enrichment** with reverse DNS and, optionally, country and ASN from GeoIP databases.
- **DNS checks** that flag common DMARC and SPF record mistakes.
- **Multi-tenant**: organizations with owner, admin and viewer roles, and email invitations.
- **Single sign-on** through any OIDC provider. The bundled stack ships with [Zitadel](https://zitadel.com), which adds MFA, passkeys, social login and enterprise SSO.
- **Self-hosted with Docker Compose**, with a horizontally scalable worker.

## Quick start

Requirements: Docker with Compose v2.20+, and `openssl`.

```sh
git clone https://github.com/rualens/rualens.git
cd rualens/deploy
./setup.sh              # writes .env with random secrets and prints the admin password
docker compose up -d    # the first start takes a minute while Zitadel initializes
```

Open <http://localhost:8080> and sign in with the admin email and password printed by `setup.sh`. Then:

1. Create an organization.
2. Add the mailbox that receives your reports under **Sources**, or import report files with **Import reports** on the Aggregate reports or Sources page (also in the command palette, ⌘K).
3. Make sure your DMARC record sends reports to that mailbox, for example
   `v=DMARC1; p=none; rua=mailto:dmarc@example.com`. A mailbox in another domain only receives the reports once that
   domain authorizes it with a TXT record `example.com._report._dmarc.<mailbox domain>` set to `v=DMARC1`; the DNS check
   of each domain flags a missing one.

To explore the UI without real reports, generate synthetic data with `scripts/generate-sample-reports.py` and upload the resulting zip file.

For deployment on a server with HTTPS, see [Production with HTTPS](https://docs.rualens.app/install/production/) in the documentation.

## Architecture

```
            ┌──────────────── Caddy (reverse proxy, TLS) ────────────────┐
            │  app domain                          auth domain           │
            ▼                                       ▼                    │
   ┌─────────────────┐   /api   ┌───────────┐   ┌──────────────────────┐ │
   │ ui (React SPA)  │ ───────▶ │ core: api │   │ Zitadel (OIDC, login)│ │
   └─────────────────┘          └─────┬─────┘   └──────────────────────┘ │
                                      │ jobs                              │
                     ┌────────────────┼──────────────┐                    │
                     ▼                ▼              ▼                    │
              ┌────────────┐  ┌──────────────┐  ┌──────────┐              │
              │ core:worker│  │core:scheduler│  │  Valkey  │              │
              └─────┬──────┘  └──────┬───────┘  └──────────┘              │
                    └────────┬───────┘                                    │
                             ▼                                            │
                       ┌────────────┐                                     │
                       │ PostgreSQL │                                     │
                       └────────────┘                                     │
```

- **core** (Go): one binary with the `api`, `worker`, `scheduler`, `migrate` and `bootstrap-zitadel` commands. The worker fetches mailboxes, parses reports, stores them in PostgreSQL and updates daily statistics.
- **ui** (React + TypeScript): the management and analysis UI.
- More details in [docs/architecture.md](docs/architecture.md).

## Development

See [docs/development.md](docs/development.md). In short:

```sh
cd core && go test ./...
cd ui && pnpm install && pnpm dev
```

## Contributing

Contributions are welcome; please read [CONTRIBUTING.md](CONTRIBUTING.md). To report a security issue, follow [SECURITY.md](SECURITY.md).

## License

RuaLens is licensed under the [GNU Affero General Public License v3.0](LICENSE). If you offer a modified version of RuaLens as a network service, the AGPL requires you to make your modified source code available to its users.

The OpenAPI specification of the API, [`core/internal/api/openapi.yaml`](core/internal/api/openapi.yaml), is licensed under [MIT-0](LICENSE-OPENAPI), so clients and integrations can be generated from it without the AGPL applying to them.
