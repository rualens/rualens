# Deployment

RuaLens ships as a Docker Compose stack in [`deploy/`](../deploy).

## Local / evaluation

```sh
cd deploy
./setup.sh
docker compose up -d
```

- UI: <http://localhost:8080>
- Zitadel console: <http://auth.localhost:8080/ui/console>

Chrome, Firefox and Safari resolve `*.localhost` to `127.0.0.1`. If yours does not, add `127.0.0.1 auth.localhost` to `/etc/hosts`.

## Production with HTTPS

You need two DNS names pointing to the server, for example `dmarc.example.com` and `auth.example.com`. Set the URLs and the matching Zitadel settings in `deploy/.env`:

```sh
RUALENS_PUBLIC_URL=https://dmarc.example.com
AUTH_PUBLIC_URL=https://auth.example.com
PROXY_HTTP_PORT=80
PROXY_HTTPS_PORT=443
ZITADEL_DOMAIN=auth.example.com
ZITADEL_EXTERNALPORT=443
ZITADEL_EXTERNALSECURE=true
ZITADEL_PUBLIC_SCHEME=https
RUALENS_ADMIN_EMAIL=you@example.com
```

`PROXY_HTTPS_PORT` must be the port of the URLs (443 when they have none); plain HTTP on `PROXY_HTTP_PORT` redirects to HTTPS. Then choose where the certificates come from with `PROXY_TLS` and run `docker compose up -d`.

| `PROXY_TLS` | Certificates |
|---|---|
| `auto` (default) | Caddy obtains and renews them from Let's Encrypt. The names must be public and ports 80 or 443 reachable from the internet. |
| `internal` | Signed by a local certificate authority that Caddy creates and keeps in the `caddy-data` volume. For internal networks and testing; browsers warn until you trust its root certificate. |
| `custom` | Your own certificate: put the full chain in `deploy/certs/cert.pem` and the key in `deploy/certs/key.pem`. It must cover both host names (a SAN or wildcard certificate). After renewing it, run `docker compose restart proxy`. |
| `external` | None: another reverse proxy in front terminates TLS (see below). |

To trust the local authority of `internal`, export its root certificate and install it on the devices that open RuaLens:

```sh
docker compose cp proxy:/data/caddy/pki/authorities/local/root.crt rualens-root.crt
# macOS:
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain rualens-root.crt
```

On Windows, import it into "Trusted Root Certification Authorities"; on Linux, copy it to `/usr/local/share/ca-certificates/` and run `update-ca-certificates`. The root stays the same as long as the `caddy-data` volume is kept.

To try HTTPS locally, use `https://localhost:8443` and `https://auth.localhost:8443` with `PROXY_HTTPS_PORT=8443`, `ZITADEL_EXTERNALPORT=8443`, `ZITADEL_EXTERNALSECURE=true`, `ZITADEL_PUBLIC_SCHEME=https` and `PROXY_TLS=internal`.

`ZITADEL_DOMAIN` is fixed when the Zitadel instance is first created and must match the host of `AUTH_PUBLIC_URL`. Switching an existing stack from HTTP to HTTPS on the same host names only needs the settings above: `bootstrap` moves the existing users to the new issuer URL, so they keep their organizations; changing the host name later makes Zitadel answer "Instance not found" (see the Zitadel documentation on custom domains).

### Behind an existing reverse proxy

When another reverse proxy (nginx, Traefik, a load balancer…) already holds port 443, let it terminate TLS and forward plain HTTP to RuaLens:

```sh
RUALENS_PUBLIC_URL=https://dmarc.example.com
AUTH_PUBLIC_URL=https://auth.example.com
PROXY_TLS=external
PROXY_HTTP_PORT=8080
ZITADEL_DOMAIN=auth.example.com
ZITADEL_EXTERNALPORT=443
ZITADEL_EXTERNALSECURE=true
ZITADEL_PUBLIC_SCHEME=https
```

With `PROXY_TLS=external` the `proxy` service serves both host names over plain HTTP on port 8080, without redirecting to HTTPS, while the URLs keep `https://`. Configure your proxy to:

- forward both host names to port `PROXY_HTTP_PORT` of the RuaLens host, keeping the original `Host` header;
- set `X-Forwarded-Proto: https` and `X-Forwarded-For`;
- allow HTTP/1.1 upgrades and long requests (report uploads can take a while).

RuaLens trusts the `X-Forwarded-*` headers only from private networks (`private_ranges`). If your proxy reaches it from another address, list its addresses or CIDR ranges, separated by spaces, in `PROXY_TRUSTED_PROXIES`. Do not publish port 8080 to the internet in this mode: only your proxy should reach it.

## Scaling

- More worker replicas process more mailboxes in parallel:

  ```sh
  docker compose up -d --scale worker=4
  ```

- `RUALENS_WORKER_CONCURRENCY` (default 10) sets the number of jobs each worker runs at once.

## GeoIP enrichment

Reverse DNS works out of the box. For country and ASN, put MaxMind DB files in `deploy/geoip/` and point to them in `.env`. Two options:

- [DB-IP Lite](https://db-ip.com/db/lite.php): free, CC BY 4.0, no account needed. Attribution is required.
- [MaxMind GeoLite2](https://dev.maxmind.com/geoip/geolite2-free-geolocation-data): free account required.

```sh
RUALENS_GEOIP_COUNTRY_DB=/geoip/dbip-country-lite.mmdb
RUALENS_GEOIP_ASN_DB=/geoip/dbip-asn-lite.mmdb
```

Restart the worker after updating the files.

## Email

RuaLens sends email (invitations, notifications) through an SMTP server you provide. Without `RUALENS_SMTP_HOST` email features are disabled.

```sh
RUALENS_SMTP_HOST=smtp.example.com
RUALENS_SMTP_PORT=587
RUALENS_SMTP_USERNAME=dmarc@example.com
RUALENS_SMTP_PASSWORD=...
RUALENS_SMTP_FROM="RuaLens <dmarc@example.com>"
RUALENS_SMTP_TLS=starttls
```

Emails are sent by the worker and retried when the server is unavailable. Check the settings with:

```sh
docker compose exec worker rualens send-test-email you@example.com
```

`RUALENS_SMTP_TLS=none` is meant for local relays and test servers such as Mailpit; credentials are only sent over TLS or to localhost.

## Mailbox connectors

Besides IMAP, sources can read Gmail and Microsoft 365 mailboxes through their APIs. These connectors sign in with OAuth, so the instance needs an OAuth app registered with each provider you want to offer:

- set the client id and secret variables listed in the [configuration reference](#configuration-reference);
- register `<RUALENS_PUBLIC_URL>/api/v1/oauth/callback` as the redirect URI of the app.

A provider appears in the "Add source" options only when its app is configured.

### Gmail

1. In the [Google Cloud console](https://console.cloud.google.com), create or pick a project and enable the **Gmail API**.
2. Under **Google Auth Platform → Branding/Audience**, configure the consent screen:
   - **Internal** if the mailboxes belong to your Google Workspace organization: no review and no token expiry;
   - **External** otherwise. While the app is in **Testing**, only the listed test users can connect and Google revokes the authorization after 7 days, so sources must be reconnected weekly. Publishing an app that uses the restricted `gmail.modify` scope requires Google's verification.
3. Under **Data access**, add the scope `https://www.googleapis.com/auth/gmail.modify`.
4. Under **Clients**, create an OAuth client of type **Web application** with the redirect URI `<RUALENS_PUBLIC_URL>/api/v1/oauth/callback`.
5. Set the variables and restart the api and worker:

   ```sh
   RUALENS_GOOGLE_CLIENT_ID=<client id>
   RUALENS_GOOGLE_CLIENT_SECRET=<client secret>
   ```

A Gmail source reads one label (`INBOX` by default). To pick reports out of a busy mailbox, create a Gmail filter that applies a label, e.g. `DMARC`, to messages sent to your `rua=` address, and read that label. The label to move reports to is created if missing: reports get it and lose the label they were read from.

### Microsoft 365

1. In the [Microsoft Entra admin center](https://entra.microsoft.com), open **App registrations → New registration**:
   - choose who can sign in: your organization only (single tenant) or any organization (multitenant);
   - add a **Web** redirect URI `<RUALENS_PUBLIC_URL>/api/v1/oauth/callback`.
2. Under **Certificates & secrets**, create a client secret. Note its value and expiry date: sources stop syncing when it expires, until you set a new one.
3. Under **API permissions**, add the delegated Microsoft Graph permissions `offline_access`, `Mail.ReadWrite`, `User.Read` (to show the account a source is connected as) and, to read shared mailboxes, `Mail.ReadWrite.Shared`. Grant admin consent if your tenant requires it.
4. Set the variables and restart the api and worker:

   ```sh
   RUALENS_MICROSOFT_CLIENT_ID=<Application (client) ID>
   RUALENS_MICROSOFT_CLIENT_SECRET=<secret value>
   RUALENS_MICROSOFT_TENANT=<Directory (tenant) ID>   # or "organizations" for a multitenant app
   ```

When adding the source, leave the mailbox empty to read the mailbox of the account you sign in with, or enter a shared mailbox that account has full access to. The folder is a path such as `Inbox/DMARC`; `Inbox` and the other standard folders work whatever the mailbox language. A folder to move processed messages to is created if missing.

For every source, IMAP, Gmail or Microsoft 365, only messages that contain a report are moved. With "mark processed messages as read", every message RuaLens has handled is marked as read. Messages without any report (bounces, replies, newsletters) stay where they are unless "delete messages without reports" is on; Gmail moves them to the Trash and Microsoft 365 to Deleted Items.

A mailbox used only for reports can stay empty with "delete processed messages" (`delete_processed`): every message RuaLens has read, with or without a report, is deleted once its reports are stored, never before, so a failed import leaves it in place for the next check. It replaces the options above and cannot be combined with them.

A message holding a report that cannot be read is never moved or deleted, so it can be inspected. New sources are checked once a day unless another interval is set, since receivers send aggregate reports daily. When a provider revokes the authorization (password change, consent withdrawn, token expired), the source shows an error and must be reconnected from the Sources page.

## Backups

Back up, together:

- the `rualens` and `zitadel` databases;
- `.env`: the encryption key and the Zitadel master key cannot be recovered;
- the `zitadel-bootstrap` volume: the access tokens RuaLens and the Zitadel login use to call Zitadel, which Zitadel writes only when it creates its instance. Without them a restored stack does not start: `bootstrap` stops with an error about this volume;
- the `caddy-data` volume: the HTTPS certificates and, with `PROXY_TLS=internal`, the local certificate authority your devices trust.

Run in `deploy` while the stack is running:

```sh
mkdir -p backup
docker compose exec -T postgres pg_dump -U postgres -Fc rualens > backup/rualens.dump
docker compose exec -T postgres pg_dump -U postgres -Fc zitadel > backup/zitadel.dump
for v in zitadel-bootstrap caddy-data; do
  docker run --rm -v "rualens_$v:/data:ro" -v "$PWD/backup:/backup" alpine tar czf "/backup/$v.tar.gz" -C /data .
done
```

The volume names start with the Compose project name, `rualens` unless you set `COMPOSE_PROJECT_NAME`.

To restore, on a stack with the same `.env` and release, stop everything but PostgreSQL, replace both databases and both volumes, then start the stack. On a new server, `up --no-start` creates the volumes first:

```sh
docker compose stop
docker compose up --no-start
docker compose up -d postgres
for db in rualens zitadel; do
  docker compose exec -T postgres psql -U postgres -v ON_ERROR_STOP=1 \
    -c "DROP DATABASE $db WITH (FORCE)" -c "CREATE DATABASE $db OWNER $db"
  docker compose exec -T postgres pg_restore -U postgres -d $db --exit-on-error < backup/$db.dump
done
for v in zitadel-bootstrap caddy-data; do
  docker run --rm -v "rualens_$v:/data" -v "$PWD/backup:/backup:ro" alpine \
    sh -c "find /data -mindepth 1 -delete && tar xzf /backup/$v.tar.gz -C /data"
done
docker compose up -d
```

`bootstrap` should exit with code 0 (`docker compose ps -a`).

## Sign-in with Google, Microsoft or another provider

The bundled Zitadel can offer "Sign in with ..." buttons on its login page. `bootstrap` creates the providers from the `RUALENS_IDP_*` variables and keeps them in sync: after changing them, run `docker compose up -d bootstrap`. Users are created on their first sign-in, and an existing user with the same email is linked to the provider. Register `<AUTH_PUBLIC_URL>/idps/callback` as redirect URI at each provider.

- **Google**: in the [Google Cloud console](https://console.cloud.google.com/apis/credentials), create an OAuth client of type **Web application** and set `RUALENS_IDP_GOOGLE_CLIENT_ID` and `RUALENS_IDP_GOOGLE_CLIENT_SECRET`.
- **Microsoft (Entra ID)**: create an app registration with a **Web** redirect URI and a client secret, and set `RUALENS_IDP_ENTRA_CLIENT_ID` and `RUALENS_IDP_ENTRA_CLIENT_SECRET`. Set `RUALENS_IDP_ENTRA_TENANT_ID` to admit only your tenant; when empty, any work or school account can sign in.
- **Any OIDC provider** (Keycloak, Okta, Authentik, ...): create a confidential client and set `RUALENS_IDP_OIDC_ISSUER`, `RUALENS_IDP_OIDC_CLIENT_ID`, `RUALENS_IDP_OIDC_CLIENT_SECRET` and the button label `RUALENS_IDP_OIDC_NAME`.

Zitadel refuses to connect to private and loopback addresses. A provider on your own network (such as a Keycloak on the LAN) needs a shorter deny list in `compose.override.yml`, keeping the ranges you do not use:

```yaml
services:
  zitadel-api:
    environment:
      # Zitadel's default list without 10.0.0.0/8, where the provider runs.
      ZITADEL_HTTPCLIENT_DENYLIST: "localhost,0.0.0.0/8,100.64.0.0/10,127.0.0.0/8,169.254.0.0/16,172.16.0.0/12,192.168.0.0/16,198.18.0.0/15,::/128,::1/128,fc00::/7,fe80::/10"
```

With `RUALENS_IDP_ONLY=true` the username and password form is hidden, so everyone signs in through a provider; keep a provider account for the administrator first. Removing a provider's variables takes it off the login page but keeps it in Zitadel, so linked accounts survive if it comes back. Providers added by hand in the Zitadel console are left alone.

## Using another OIDC provider

The core works with any OIDC provider that issues JWT access tokens: Entra ID, Keycloak, Authentik, Okta and others. The Compose stack then runs without Zitadel:

- create `.env` with `./setup.sh --external-idp` (or answer `n` at its prompt), or uncomment `COMPOSE_FILE=compose.yml:compose.external-idp.yml` in an existing `.env`;
- set the variables below and run `docker compose up -d`.

The override disables the Zitadel services and the auth site of the proxy; `AUTH_PUBLIC_URL` and the `ZITADEL_*` settings are ignored. It needs Docker Compose 2.24.4 or later. With `COMPOSE_FILE` set, Compose no longer loads `compose.override.yml` by itself: append it to the list, e.g. `COMPOSE_FILE=compose.yml:compose.external-idp.yml:compose.override.yml`. Without Compose, run the core and ui images with your own proxy and pass the same variables to the api.

| Variable | Value |
|---|---|
| `RUALENS_OIDC_ISSUER` | Issuer URL |
| `RUALENS_OIDC_CLIENT_ID` | Public client using PKCE, with redirect URI `<RUALENS_PUBLIC_URL>/auth/callback` |
| `RUALENS_OIDC_AUDIENCES` | Extra accepted `aud` values, if the access token audience is not the client id |
| `RUALENS_OIDC_SCOPES` | Scopes the web UI requests, e.g. to get an access token for RuaLens |
| `RUALENS_OIDC_TRUST_EMAIL` | `true` if the provider only issues verified emails but does not send `email_verified` |

The user's email and name are read from the access token and, when the provider accepts that token there, from its userinfo endpoint. Invitations are matched on verified emails only.

Google cannot be used directly: its access tokens are opaque, so RuaLens cannot check that they were issued for it, and a browser app cannot keep the client secret Google requires. Add Google as an identity provider of the bundled Zitadel instead (see above).

### Entra ID

1. In the [Microsoft Entra admin center](https://entra.microsoft.com), create an app registration with a **Single-page application** redirect URI `<RUALENS_PUBLIC_URL>/auth/callback`.
2. Under **Expose an API**, set the Application ID URI (`api://<client id>`) and add a scope named `access`.
3. In the **Manifest**, set `"requestedAccessTokenVersion": 2`, so access tokens carry the same issuer as the discovery document.
4. Under **Token configuration**, add the optional claims `email` and `upn` to the access token.
5. Set:

   ```sh
   RUALENS_OIDC_ISSUER=https://login.microsoftonline.com/<tenant id>/v2.0
   RUALENS_OIDC_CLIENT_ID=<client id>
   RUALENS_OIDC_SCOPES="openid profile email offline_access api://<client id>/access"
   RUALENS_OIDC_TRUST_EMAIL=true
   ```

Entra ID does not send `email_verified`. With `RUALENS_OIDC_TRUST_EMAIL=true` the emails of your tenant are trusted, which is right for a single-tenant app; leave it off when guests or other tenants can sign in.

### Keycloak

1. In your realm, create an OpenID Connect client with **Client authentication** off, **Standard flow** on and PKCE method `S256`. Set the redirect URI to `<RUALENS_PUBLIC_URL>/auth/callback` and the web origin to `<RUALENS_PUBLIC_URL>`.
2. Access tokens get the audience `account` by default. Add an **Audience** mapper to the client's dedicated scope with the client itself as included audience, or set `RUALENS_OIDC_AUDIENCES=account`.
3. Set:

   ```sh
   RUALENS_OIDC_ISSUER=https://<keycloak host>/realms/<realm>
   RUALENS_OIDC_CLIENT_ID=<client id>
   ```

## Role mapping from groups

Organization owners can grant roles to the groups of the identity provider under **Settings → Group mappings**: every member of a mapped group becomes a member of the organization with the mapped role, and the highest role wins when several groups are mapped. The groups are read from the `RUALENS_OIDC_GROUPS_CLAIM` claim (default `groups`) of the access token and userinfo at sign-in, and again every hour while the user is active; a change to the mappings applies at once to everyone whose groups are known.

- The claim may be a list, a single string or an object whose keys are the groups (such as Zitadel's `urn:zitadel:iam:org:project:roles`). A dotted path reads nested claims, e.g. `realm_access.roles` for Keycloak realm roles.
- Memberships from mappings follow the groups: they are updated or removed when the groups change, and cannot be edited by hand. Manual memberships (the creator of an organization, accepted invitations) are never changed.
- The last owner of an organization is never removed or demoted by a mapping.

**Through the bundled Zitadel**: the groups that Google, Microsoft or another provider sends at sign-in are forwarded to RuaLens automatically. `bootstrap` installs Zitadel actions that send each external sign-in to the API (over the internal `actions` network, as `rualens-api`), and RuaLens adds the groups of the user's last external sign-in to the `groups` claim of the tokens Zitadel issues. `RUALENS_IDP_GROUPS_CLAIM` (default `groups`) names the claim the providers send them in; set up the providers as below. The actions network uses `198.51.100.0/24`, a range reserved for documentation that Zitadel does not refuse; change it with `RUALENS_ACTIONS_SUBNET` if it clashes, e.g. with a second stack on the same host. Users who signed in before the actions were installed get their groups at their next sign-in. To see which claims a provider sends, set `RUALENS_LOG_LEVEL=debug` and look for `identity provider sign-in` in the API logs: it lists the claim names of the ID token and of the provider data, and how many groups were found.

**Entra ID**: under **Token configuration**, add a groups claim for the access token. Entra ID puts at most 200 groups in a token; beyond that it sends a reference instead and RuaLens keeps the user's memberships unchanged. Through the bundled Zitadel, add the claim to the ID token as well. Choose **Groups assigned to the application** and assign the relevant groups to the enterprise application to stay below the limit; assigning groups needs Entra ID P1 or P2, and without assigned groups the claim is left out. Otherwise choose **Security groups** (or **All groups** for Microsoft 365 groups). The claim holds group object ids, so map the ids, not the names.

**Keycloak**: add a **Group Membership** mapper to the client's dedicated scope with token claim name `groups`, **Full group path** off, and **Add to access token** and **Add to userinfo** on. To map realm roles instead, set `RUALENS_OIDC_GROUPS_CLAIM=realm_access.roles`.

## Configuration reference

| Variable | Default | Description |
|---|---|---|
| `PROXY_TLS` | `auto` | Compose: certificates for `https://` URLs: `auto`, `internal`, `custom`, or `external` behind a proxy that terminates TLS |
| `PROXY_TRUSTED_PROXIES` | `private_ranges` | Compose, with `PROXY_TLS=external`: addresses or CIDR ranges of the proxy in front, whose `X-Forwarded-*` headers are kept |
| `PROXY_HTTP_PORT` / `PROXY_HTTPS_PORT` | `8080` / `8443` | Compose: host port of plain HTTP and port of the `https://` URLs |
| `RUALENS_DATABASE_URL` | – | PostgreSQL connection string |
| `RUALENS_REDIS_URL` | `redis://localhost:6379/0` | Valkey/Redis URL for the job queue |
| `RUALENS_ENCRYPTION_KEY` | – | 32 bytes, base64 encoded; encrypts source credentials |
| `RUALENS_PUBLIC_URL` | `http://localhost:8080` | Public URL of the web UI |
| `RUALENS_LISTEN_ADDR` | `:8000` | API listen address |
| `RUALENS_AUTO_MIGRATE` | `true` | Apply migrations when the API starts |
| `RUALENS_OIDC_ISSUER` | – | OIDC issuer URL |
| `RUALENS_OIDC_INTERNAL_URL` | – | Private address for reaching the issuer (keeps the public Host header) |
| `RUALENS_OIDC_CLIENT_ID` | from `settings` | Client id of the web UI |
| `RUALENS_OIDC_AUDIENCES` | – | Comma-separated extra accepted audiences |
| `RUALENS_OIDC_SCOPES` | `openid profile email` | Scopes requested by the web UI |
| `RUALENS_OIDC_TRUST_EMAIL` | `false` | Treat emails as verified when the provider does not send `email_verified` (Entra ID) |
| `RUALENS_OIDC_GROUPS_CLAIM` | `groups` | Claim, or dotted path, with the user's groups for group role mappings |
| `RUALENS_IDP_GOOGLE_CLIENT_ID` / `RUALENS_IDP_GOOGLE_CLIENT_SECRET` | – | Google sign-in on the bundled Zitadel login page (read by `bootstrap-zitadel`) |
| `RUALENS_IDP_ENTRA_CLIENT_ID` / `RUALENS_IDP_ENTRA_CLIENT_SECRET` | – | Microsoft sign-in on the bundled Zitadel login page |
| `RUALENS_IDP_ENTRA_TENANT_ID` | – | Tenant admitted by Microsoft sign-in; any organization when empty |
| `RUALENS_IDP_OIDC_ISSUER` / `RUALENS_IDP_OIDC_CLIENT_ID` / `RUALENS_IDP_OIDC_CLIENT_SECRET` | – | Another OIDC provider on the bundled Zitadel login page |
| `RUALENS_IDP_OIDC_NAME` | `Single sign-on` | Button label of that provider |
| `RUALENS_IDP_OIDC_SCOPES` | `openid profile email` | Scopes requested from that provider |
| `RUALENS_IDP_GROUPS_CLAIM` | `groups` | Claim with the groups that the providers of the bundled Zitadel send; forwarded to RuaLens |
| `RUALENS_ZITADEL_ACTIONS_URL` | – | Address Zitadel reaches the API at, for forwarding groups (`bootstrap-zitadel`; Compose sets `http://rualens-api:8000`) |
| `RUALENS_IDP_ONLY` | `false` | Hide the username and password form when a provider is set |
| `RUALENS_ALLOW_ORG_CREATION` | `true` | Whether any user can create organizations |
| `RUALENS_DEFAULT_LOCALE` | `en` | Language of emails to users who have not chosen one and of email channels without a language; one of the languages RuaLens ships (`en`, `it`) |
| `RUALENS_SMTP_HOST` | – | SMTP server; email is disabled when empty |
| `RUALENS_SMTP_PORT` | `587` / `465` / `25` | SMTP port; the default depends on `RUALENS_SMTP_TLS` |
| `RUALENS_SMTP_USERNAME` / `RUALENS_SMTP_PASSWORD` | – | SMTP credentials (PLAIN auth); no authentication when empty |
| `RUALENS_SMTP_FROM` | – | Sender address, optionally with a name, e.g. `RuaLens <dmarc@example.com>`; required with `RUALENS_SMTP_HOST` |
| `RUALENS_SMTP_TLS` | `starttls` | `starttls`, `tls` (implicit TLS) or `none` |
| `RUALENS_GOOGLE_CLIENT_ID` / `RUALENS_GOOGLE_CLIENT_SECRET` | – | OAuth client for Gmail sources; Gmail is unavailable when empty |
| `RUALENS_MICROSOFT_CLIENT_ID` / `RUALENS_MICROSOFT_CLIENT_SECRET` | – | OAuth client for Microsoft 365 sources; Microsoft 365 is unavailable when empty |
| `RUALENS_MICROSOFT_TENANT` | `common` | Tenant id or domain of the Microsoft 365 app, or `common`, `organizations` |
| `RUALENS_WEBHOOK_ALLOW_PRIVATE` | `false` | Allow webhooks to private, loopback and link-local addresses; see [webhooks.md](webhooks.md) |
| `RUALENS_GEOIP_COUNTRY_DB` / `RUALENS_GEOIP_ASN_DB` | – | Paths to MaxMind DB files |
| `RUALENS_WORKER_CONCURRENCY` | `10` | Concurrent jobs per worker |
| `RUALENS_SCHEDULER_INTERVAL` | `30s` | How often due sources are checked |
| `RUALENS_ALERT_INTERVAL` | `1h` | How often each organization's alert rules are evaluated (at least `1m`) |
| `RUALENS_DNS_CHECK_INTERVAL` | `6h` | How often the DMARC and SPF records of each domain are checked for changes (at least `10m`) |
| `RUALENS_MAX_UPLOAD_MB` | `25` | Maximum upload request size |
| `RUALENS_RETENTION_AGGREGATE_DAYS` | `365` | Days new organizations keep aggregate and TLS reports (at least `30`; `0` keeps them forever). Owners can change it in the settings; existing organizations keep their own |
| `RUALENS_RETENTION_FORENSIC_DAYS` | `365` | Days new organizations keep failure reports (at least `30`; `0` keeps them forever) |
| `RUALENS_RETENTION_RAW_DAYS` | `365` | Days new organizations keep the original report payloads (at least `1`; `0` keeps them forever); the parsed reports stay |
| `RUALENS_RETENTION_STATS_DAYS` | `365` | Days new organizations keep the daily statistics behind charts and trends (at least `30`; `0` keeps them forever) |
| `RUALENS_RETENTION_AUDIT_DAYS` | `365` | Days new organizations keep the audit log (at least `30`; `0` keeps it forever) |
| `RUALENS_LOG_LEVEL` / `RUALENS_LOG_FORMAT` | `info` / `json` | Logging (`text` for human-readable logs) |
