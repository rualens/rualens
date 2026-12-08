# Development

## Prerequisites

- Go 1.27+
- Node.js 24+ and pnpm 12
- Docker with Compose (for PostgreSQL, Valkey and Zitadel)

## Running locally

The simplest loop runs the dependencies and Zitadel in Docker, and the core and web UI on the host.

1. Start the stack once so Zitadel is initialized and the OIDC app exists:

   ```sh
   cd deploy && ./setup.sh && docker compose up -d
   ```

2. Stop the containers you want to run from source:

   ```sh
   docker compose stop api worker scheduler
   ```

3. Expose PostgreSQL and Valkey to the host. Create `deploy/compose.override.yml`:

   ```yaml
   services:
     postgres:
       ports: ["5432:5432"]
     valkey:
       ports: ["6379:6379"]
   ```

   Then run `docker compose up -d` again.

4. Run the core with the values from `deploy/.env`:

   ```sh
   cd core
   export RUALENS_DATABASE_URL="postgres://rualens:$RUALENS_DB_PASSWORD@localhost:5432/rualens?sslmode=disable"
   export RUALENS_REDIS_URL=redis://localhost:6379/0
   export RUALENS_ENCRYPTION_KEY=...           # same as in .env
   export RUALENS_OIDC_ISSUER=http://auth.localhost:8080
   export RUALENS_LOG_FORMAT=text
   go run ./cmd/rualens all
   ```

5. Run the web UI. Vite proxies `/api` to `localhost:8000`:

   ```sh
   cd ui && pnpm install && pnpm dev
   ```

   Open <http://localhost:5173>. Add `http://localhost:5173/auth/callback` as a redirect URI of the "RuaLens Web" application in the Zitadel console, or set `RUALENS_PUBLIC_URL=http://localhost:5173` and re-run `go run ./cmd/rualens bootstrap-zitadel` with `RUALENS_ZITADEL_PAT_FILE` pointing to a copy of the token.

6. To work on the sign-in pages, run the login on the host as well. It needs the token of Zitadel's login client,
   which the stack keeps in its bootstrap volume:

   ```sh
   cd login && pnpm install && pnpm generate
   docker compose -f ../deploy/compose.yml exec zitadel-login cat /zitadel/bootstrap/login-client.pat
   ```

   Create `login/apps/login/.env.local`:

   ```sh
   ZITADEL_API_URL=http://127.0.0.1:8080
   ZITADEL_SERVICE_USER_TOKEN=...               # the token above
   ZITADEL_SESSION_COOKIE_SECRET=...            # LOGIN_SESSION_COOKIE_SECRET from .env
   CUSTOM_REQUEST_HEADERS=Host:auth.localhost,X-Forwarded-Proto:http
   ```

   Run `PORT=3100 pnpm dev` in `login/apps/login`, and make the stack's `zitadel-login` forward to it with a
   `deploy/compose.override.yml`:

   ```yaml
   services:
     zitadel-login:
       image: alpine/socat
       entrypoint: [socat]
       command: tcp-listen:3000,fork,reuseaddr tcp:host.docker.internal:3100
       healthcheck:
         test: [CMD, "true"]
       extra_hosts: ["host.docker.internal:host-gateway"]
   ```

   Sign in from the app as usual. [`login/README.md`](../login/README.md) explains the fork and how to update it to a
   new Zitadel release.

## Tests and checks

```sh
cd core && make lint test
cd ui && pnpm lint && pnpm i18n:check && pnpm build
cd login && pnpm lint && pnpm test && pnpm build
```

UI text lives in translation catalogs; see [translations.md](translations.md).

## Database migrations

Migrations live in `core/internal/db/migrations` and use [goose](https://github.com/pressly/goose) annotations. Add a new numbered file; never edit a migration that has been released.

## Project layout

```
core/
  cmd/rualens/          entrypoint and subcommands
  internal/api/         HTTP handlers
  internal/auth/        OIDC token verification, user provisioning
  internal/dmarc/       report parsers and extraction (no I/O)
  internal/ingest/      storing reports and statistics
  internal/sources/     mailbox connectors
  internal/jobs/        queue, worker, scheduler
  internal/notify/      email, templates and notification channels
  internal/enrich/      reverse DNS and GeoIP
  internal/dnscheck/    DMARC/SPF record checks
  internal/zitadel/     IdP bootstrap
ui/
  src/pages/            one file per screen
  src/components/       shared UI
  src/lib/              API client, hooks, types, formatting
login/                  sign-in pages, a fork of Zitadel's login (MIT)
deploy/                 Docker Compose stack
```
