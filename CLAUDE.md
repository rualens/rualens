# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

RuaLens is a self-hosted DMARC report analyzer (AGPL-3.0, open source with a planned SaaS edition). Monorepo: `core/` (Go engine and API), `ui/` (React SPA), `login/` (sign-in pages, a fork of Zitadel's login), `deploy/` (Docker Compose stack). Everything in the repo — code, comments, docs, commit messages — is written in English.

## Commands

Core (run in `core/`, Go 1.27+):

```sh
make build                  # bin/rualens, version injected via ldflags
make lint                   # go vet + gofmt check
make test                   # go test -race ./...
go test ./internal/dmarc -run TestParseAggregate     # single test
go run ./cmd/rualens all    # api + worker + scheduler in one process
```

Tests that need PostgreSQL (e.g. `internal/ingest`) skip unless `RUALENS_TEST_DATABASE_URL` is set, e.g. `postgres://postgres:postgres@localhost:5432/rualens_test?sslmode=disable` (CI provides one). `TestQueues` in `internal/jobs` likewise needs a Valkey or Redis server at `RUALENS_TEST_REDIS_URL`.

UI (run in `ui/`, Node 24, pnpm 12 pinned via `packageManager`):

```sh
pnpm install
pnpm dev          # Vite on :5173, proxies /api to $RUALENS_API_URL or localhost:8000
pnpm lint         # oxlint
pnpm build        # tsc -b && vite build
```

Login (run in `login/`, same Node and pnpm): `pnpm install`, `pnpm generate` (fetches Zitadel's API definitions for `ZITADEL_VERSION` and builds the client libraries), `pnpm dev`, `pnpm lint`, `pnpm test`, `pnpm build`.

Full stack (run in `deploy/`): `./install.sh --local --yes --no-start` once to generate `.env`, then `docker compose up -d --build`. `install.sh` also installs a release without a clone (see `README.md`). App on http://localhost:8080, Zitadel on http://auth.localhost:8080. See `docs/development.md` for running core/UI from source against the containerized dependencies.

`scripts/generate-sample-reports.py --days N --out file.zip` produces synthetic reports for upload testing.

## Architecture

**One binary, many roles.** `core/cmd/rualens/main.go` dispatches subcommands: `api`, `worker`, `scheduler`, `all`, `migrate`, `bootstrap-zitadel`, `healthcheck`, `version`. Compose runs api/worker/scheduler as separate containers from the same image; `bootstrap` is a one-shot that runs migrations and provisions the OIDC app in Zitadel.

**Ingestion pipeline.**
- `internal/dmarc` is pure parsing with no I/O: `Extract` unwraps gzip/zip/MIME emails, `ParseAggregate` handles RFC 7489 and DMARCbis XML (namespace-agnostic), `ParseForensic` handles ARF failure reports.
- `internal/ingest` stores reports in one transaction and increments the `daily_stats` rollup in that same transaction. Reports are deduplicated on (org, reporter, report_id, policy_domain), and the outcome is imported, duplicate or invalid.
- Entry points into ingest:
  - the upload API endpoint;
  - `internal/sources` connectors (currently IMAP; Gmail and Microsoft 365 API connectors are planned). A connector implements the `Connector` interface and keeps an opaque per-source state, such as UID validity and last UID for IMAP.
- `internal/jobs` uses asynq on Valkey:
  - the scheduler claims due sources with `FOR UPDATE SKIP LOCKED` and enqueues fetch tasks, made unique for 1h;
  - the worker takes a lease through `sources.running_since`, fetches, ingests and saves the connector state;
  - new IPs are queued for `internal/enrich`, which adds reverse DNS plus optional GeoIP/ASN from mmdb files and caches results in `ip_info`.

**Statistics read from `daily_stats`, not raw records.** The `/stats/*` endpoints in `internal/api/stats.go` only query the rollup. If you change what ingest stores, update the rollup increments too.

**Multi-tenancy and auth.**
- Organizations, memberships (owner/admin/viewer) and invitations live in Postgres; Zitadel only handles identity.
- Instance administrators (the verified `RUALENS_ADMIN_EMAIL` user, plus the `instance_admins` table) manage the settings every organization shares, under `/api/v1/instance`, gated by `instanceAccess`. Those settings are groups in `internal/instance`, stored in `instance_settings` (secrets sealed); any of a group's `Lock` environment variables, when set, makes the whole group come from the environment and read-only in the app.
- `internal/auth` verifies JWT access tokens via JWKS. The accepted audiences are the client and project IDs stored in the `settings` table by `bootstrap-zitadel`, plus `RUALENS_OIDC_AUDIENCES`. Users are provisioned just-in-time from userinfo.
- `auth.HTTPClient` rewrites calls to the public issuer host so they go to `RUALENS_OIDC_INTERNAL_URL`, keeping the public Host header. This is how containers reach Zitadel without hairpin DNS.

**API conventions** (`internal/api/server.go`):
- Routes live under `/api/v1`.
- Org-scoped routes sit under `/orgs/{orgID}`. The `orgAccess` middleware resolves the caller's role there, and mutations are gated with `requireRole(roleAdmin|roleOwner)`.
- Handlers have the signature `func(w, r) error` and are wrapped with `s.handle`. Return an `*apiError` (status, code, message) for client errors; any other error becomes a 500.
- Errors a person can cause carry a key the UI translates: build them with `invalid`, `conflict` or `coded` in the API, `apimsg.New` in other packages (wrapped in the API with `invalidErr`), with a literal snake_case key and an English text whose `{name}` placeholders the params fill. Add the key under `apiError` in `ui/src/locales/en.json` and `it.json`; `TestCatalog` in `internal/apimsg` fails when one is missing. `badRequest` is for mistakes of an API client, such as malformed JSON, shown in English.
- Write the HTTP response only after a DB transaction commits.
- `openapi.yaml` describes every route; tests fail when it misses a route or misstates its role or token access. Update it with any change to a route, its body or its response. It is licensed under MIT-0 (`LICENSE-OPENAPI`), not AGPL-3.0, so the documentation site and API clients can use it.

**Database.**
- Goose migrations are embedded from `core/internal/db/migrations`. Add a new numbered file; never edit a released migration.
- Source credentials are sealed with AES-256-GCM (`internal/crypto`) using `RUALENS_ENCRYPTION_KEY`, with the source ID as additional data.
- All configuration comes from `RUALENS_*` env vars (`internal/config`; the reference is in the configuration section of https://docs.rualens.app, whose CI fails when a variable of the latest release is missing from it).

**UI** (`ui/src`):
- Stack: React 19, React Router, TanStack Query, oidc-client-ts / react-oidc-context, ECharts (tree-shaken), Tailwind v4.
- `main.tsx` fetches `/api/v1/config` to build the OIDC `UserManager` at runtime, so the image carries no build-time config.
- Pages live under `/o/:orgId`. Data hooks are in `lib/hooks.ts`, the fetch wrapper in `lib/api.ts`, and API types in `lib/types.ts`, which must be kept in sync with the Go handlers.
- Colors are CSS tokens in `index.css` (light/dark); chart colors come from `lib/chartTheme.ts`. Status colors are always paired with an icon.
- oxlint enforces only-export-components, so non-component helpers belong in `lib/`.

**Login** (`login/`):
- A fork of Zitadel's login app (Next.js), MIT-licensed unlike the rest of the repository, built as `ghcr.io/rualens/rualens-login`. `login/ZITADEL_VERSION` names the Zitadel release it comes from; the `zitadel-api` image in `deploy/compose.yml` pins the same release (CI checks it), and both move together with a RuaLens release.
- RuaLens changes stay in a few places so upstream releases can be ported: tokens in `src/styles/globals.scss` and `tailwind.config.mjs`, `src/components/rualens-*.tsx`, `src/lib/rualens.ts`, the restyled shared components, `src/i18n/request.ts`, `locales/`, and fixes marked with a `RuaLens:` comment.
- Sign-up follows the `registration` instance setting: `src/lib/rualens.ts` reads it from `/api/v1/config` at `RUALENS_API_URL` and turns `allowRegister` off when it is `closed`, and Zitadel calls the API through a signed action (`internal/zitadel/actions.go`, `/api/v1/zitadel/actions/registration`) before creating a user through the login, which refuses sign-ups the setting does not allow. `login/README.md` describes the update procedure.
- Colours and texts ignore Zitadel's branding settings; the label policy set by `bootstrap` only brands Zitadel's emails and console.

**Deploy.**
- Caddy (`deploy/Caddyfile`) serves two sites built from `RUALENS_PUBLIC_URL` and `AUTH_PUBLIC_URL`:
  - the app site routes `/api` to `api:8000` and everything else to `ui:8080`;
  - the auth site routes to `zitadel-login` and `zitadel-api` over h2c.
- Postgres hosts separate databases and roles for RuaLens and Zitadel, created by `deploy/postgres/init.sh`.

## Related repositories

- `rualens/docs`: the documentation site, served at https://docs.rualens.app.
- `rualens/website`: the marketing site at https://www.rualens.app (private).
- `rualens/demo`: the public demo at https://demo.rualens.app, built by `release.yml` for each stable release (private).

All of them follow the issue, branch, merge and commit rules below; when a change needs work in another of these
repositories, follow that repository's CLAUDE.md there. This repository and `rualens/docs` are, or will be, public:
their code, docs, issues, pull requests and commits link only to the public sites and repositories, never to the
private repositories or their issues. A dependency on private work is stated in words.

## Issues and branches

Issues are grouped into milestones that match the `ROADMAP.md` sections (v0.2, v0.3, …). Each issue describes one change, and its title is the Conventional Commits title of that change. Issue bodies list dependencies ("Depends on #N").

- One branch and one pull request per issue, named `<type>/<issue>-<slug>` (e.g. `feat/1-smtp-mailer`); changes without an issue use `<type>/<slug>`. Branch from an up-to-date `main`, and start an issue only after the issues it depends on are merged.
- The pull request targets `main`, uses the issue title as its title, and has `Closes #N` in its body and in the main commit.
- Never add Claude or AI attribution anywhere: no "Generated with Claude Code" line or similar in pull requests, issues, comments, release notes or code, and no `Co-Authored-By` trailer in commits.
- Merge only when CI and the CLA check pass. Merge locally with a fast-forward (`git rebase main`, then `git merge --ff-only` and push `main`) so the atomic commits and their GPG signatures are kept; GitHub marks the pull request as merged. Do not use GitHub's squash or rebase merge.
- Dependabot (`.github/dependabot.yml`) opens weekly update pull requests on `dependabot/…` branches, the one exception to the branch naming; their titles are their commit messages. Merge them like the others, after CI. A security update gets a line under `## [Unreleased]` in `CHANGELOG.md`, committed to its branch before merging. The images of `deploy/compose.yml` are updated by hand.
- If a PR branch falls behind `main`, rebase it and push with `git push --force-with-lease origin <branch>` run as a standalone command, not chained with `&&`. Never force-push `main`. After a force-push GitHub may start CI late: wait for the run instead of closing and reopening the PR, which starts a second run that cancels the first.
- Before merging, tick the acceptance criteria in the issue body. Issues are closed by the merge, never by hand. Delete the branch locally and on GitHub afterwards.
- When every issue behind a `ROADMAP.md` item is closed, tick the item. When a milestone has no open issues, close it and prepare the release.

## CI and releases

- `ci.yml` runs only the jobs whose paths changed (`core`, `ui`, `deploy`, workflows); a workflow change runs everything. The `ci` job sums up the results and is the check to require.
- `cla.yml` sets the `cla` status of a pull request when CI starts for it (`workflow_run`) and records signatures posted as comments (`issue_comment`), with `.github/scripts/cla.mjs`. Both triggers run the default branch's files and never check out the pull request; changes to the CLA check take effect only once merged. Signatures live in `signatures/v1/cla.json` on the `cla-signatures` branch; the allowlist is in `cla.yml`. `pull_request_target` is blocked by GitHub on public repositories: do not use it.
- Core CI includes govulncheck and UI CI includes `pnpm audit --prod`. `security.yml` repeats them weekly and scans the latest published images with Trivy.
- Actions are pinned to a commit SHA with the version in a comment. Workflows must pass zizmor.
- The Go toolchain is set by the `toolchain` line in `core/go.mod`; raise it when a Go patch release fixes a vulnerability.
- Every line under `### Security` in `CHANGELOG.md` starts with its severity, taken from the advisory when there is one (`- **Critical**: …`, `**High**`, `**Medium**` or `**Low**`), and links the advisory when there is one. A release's severity is the highest of its lines.
- To release: move the `[Unreleased]` entries of `CHANGELOG.md` to a `## [X.Y.Z] - date` section in a `chore: release vX.Y.Z` commit, then push a signed `vX.Y.Z` tag. `release.yml` scans and publishes the images (amd64 and arm64) and creates the GitHub Release from that changelog section. An older tag can be published with a manual run of the workflow. For a stable release, its `demo` job then starts the Publish workflow of `rualens/demo` with the version, which rebuilds the public demo; it needs the `DEMO_DISPATCH_TOKEN` secret, a fine-grained token with Actions read and write on the demo repository only, and does nothing without it. Then publish the website with the new changelog, a manual step: instances read the releases and the severity of their security fixes from https://www.rualens.app/releases/v1.json every hour.

## Commits

Small atomic commits in strict Conventional Commits format. Scopes are `core`, `ui`, `login` and `deploy`; docs and CI use the bare type (`docs: …`, `ci: …`). No `Co-Authored-By` or other AI attribution trailers. Commits are GPG signed.

User-visible changes get a line under `## [Unreleased]` in `CHANGELOG.md`. `ROADMAP.md` holds only high-level milestones; individual tasks belong in GitHub issues.
