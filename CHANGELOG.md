# Changelog

All notable changes to RuaLens are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Until v1.0, minor versions may contain breaking changes.

## [Unreleased]

## [0.12.0] - 2026-12-16

### Added

- Each GitHub Release has the files of the `deploy` folder as `rualens-deploy-X.Y.Z.tar.gz`, with a `MANIFEST` of their SHA-256 checksums, and the install script, both signed with cosign keyless signing by the release workflow. `SECURITY.md` describes how to verify them.
- `install.sh` installs RuaLens without cloning the repository: it checks Docker and Compose, asks for the URLs, the certificates (Let's Encrypt, your own, a proxy in front or a local authority), the sign-in (the bundled Zitadel or an external OIDC provider) and the administrator, or reads them from options, derives the `ZITADEL_*` and `PROXY_*` values, checks the DNS names, downloads and verifies the deploy bundle and the images, writes `.env` with random secrets and starts the stack. Without a terminal it lists the options it misses and writes nothing. Run in a clone's `deploy` folder, it uses the clone's files.
- `install.sh --check` checks an installation without changing it: the version in `.env` and the one the API runs, the files of the deploy folder and the variables of `.env` against those of the release, a Compose override that changes the images, the read-only file system, the capabilities or the tmpfs mounts of the RuaLens services, and the signatures of the images that run. With `--target X.Y.Z` it also lists the new settings and changed files of a later release and the upgrade pages to read. It also checks the running stack: every service running and healthy and `bootstrap` completed, the public URLs answering and resolving to the server, their certificates valid for their names and not expiring within 14 days, the API reaching the OIDC issuer and its keys, PostgreSQL and Valkey, the database schema, and the free space of Docker's data; `--files` and `--stack` run only one of the two parts. It exits with 1 when a check fails, so monitoring can run it.
- `install.sh --backup DIR` writes one archive with both databases, the installation folder with `.env` and the volumes of the certificates and the Zitadel tokens, with a manifest of their checksums, readable by its owner only; `--keep N` keeps the newest N. `install.sh --restore FILE` checks the archive and the version first, asks for confirmation (or `--yes`), and restores in the installation folder or in an empty one, which is how to move RuaLens to a new server.

### Changed

- `deploy/setup.sh` is replaced by `install.sh`: it runs `install.sh` with its options and is removed in v0.13.

## [0.11.0] - 2026-12-14

### Added

- Instance administrators see how urgent an update is: a coloured chip with an icon (Critical, High, Medium, Low, Security, or Update without security fixes), a notice in its tone that asks to update as soon as possible and comes back a day after it is hidden, and the list of missing releases with their security fixes in the Status tab of the Instance page.
- Instance administrators can receive an email about each security release newer than the running version, with its severity, its security fixes and links to the release notes and the upgrade guide, in their language. A switch per administrator in the Administrators tab of the Instance page chooses who receives it, the `RUALENS_ADMIN_EMAIL` administrator by default; `RUALENS_SECURITY_NOTIFY_EMAILS` sets the recipients from the environment instead. It needs an SMTP server.
- The API limits the endpoints that test connections, sync sources, check DNS records or upload reports, per user or token and per organization, with `429 rate_limited` and `Retry-After`. The counts are kept in Valkey, so the limits hold across API replicas; they are far above what using the app needs.
- The released images are signed with cosign keyless signing by the release workflow, for each architecture too, and carry a build provenance attestation that names the workflow, its commit and the tag. `SECURITY.md` describes how to verify them.
- `rualens rotate-key` reseals the credentials of sources, notification channels and DNS provider connections and the secrets of instance settings with the key in `RUALENS_NEW_ENCRYPTION_KEY`, in one transaction that changes nothing when a value does not open with the current key; `--dry-run` only checks them. `docs/architecture.md` describes the procedure.
- The bundled Zitadel locks an account after 10 failed passwords or one-time codes, until an administrator unlocks it or the password is reset, and requires passwords of at least 12 characters. `bootstrap` sets these policies once, when they still have Zitadel's defaults, so policies changed in the Zitadel console are kept.
- The new API token expiry alert, in the system section of the alert rules, warns the organization's channels a week before an API token expires, once per token, in their language; the number of days can be changed in its rule. The token list marks the tokens that expire within 14 days. Like other new alert types, it starts disabled in existing organizations.

### Changed

- IMAP sources refuse private, loopback and link-local addresses. For a mail server on the local network, set `RUALENS_IMAP_ALLOW_PRIVATE=true`.
- The update check reads the releases from https://www.rualens.app/releases/v1.json every hour instead of asking GitHub once a day, with a conditional request that downloads nothing when they have not changed. `GET /instance/update` also returns every release newer than the running one, with its security fixes, and the highest severity among them, so a security release is not missed when a later release has none.
- The RuaLens containers of the Compose stack run without capabilities, with `no-new-privileges` and a read-only root file system; they write only to tmpfs mounts and their volumes. The bundled proxy, PostgreSQL, Valkey and Zitadel run with `no-new-privileges`. A customized Compose file needs the same tmpfs paths, listed in `docs/architecture.md`.
- The alert rules page lists the rules about DMARC data (senders, pass rates, reports, DNS records, the rollout) and those about the system (sources that keep failing) in two sections.
- Updated dependencies: pgx 5.13, goose 3.30, go-jose 4.1.9, zap 1.28, libopenapi 0.45, golang.org/x/net 0.63 and go-imap 2.0.0-beta.9 in the core; i18next 27, react-i18next 17.1.13, Vite 8.4, React Router 8.5.3, TanStack Query 5.108 and Lucide 1.84 in the UI.

### Fixed

- Raw report downloads and CSV exports are sent with `X-Content-Type-Options: nosniff` and a policy that keeps them from loading or running anything when opened on their own.
- The proxy sends `Strict-Transport-Security` on HTTPS sites, so browsers refuse plain HTTP for a year. With `PROXY_TLS=external` the proxy in front sends it.
- The web UI is sent with a `Content-Security-Policy` that allows scripts from its own origin only; `RUALENS_CSP_CONNECT_SRC` of the `ui` image adds origins the UI may connect to, which the Compose stack sets to the bundled Zitadel's URL. API responses are sent with `nosniff` and a policy that allows nothing.
- Destructive actions, such as deleting a source or a domain, ask for confirmation in the app's own dialog instead of the browser's, in dark mode too; a failure stays in the dialog.
- A new OVHcloud connection uses the `ovh-eu` endpoint the form shows, instead of being refused until another endpoint is picked.
- A DNS provider connection can be removed from its card, through a "More actions" menu as on source cards, besides its edit dialog.
- The DMARC record suggested for a domain without one, or with one that has no `rua` tag, sends aggregate reports to the address of the organization's first source, with a field to choose another address or none, and the authorization record an address on another domain needs. Applying it through a DNS provider follows the address chosen.
- The messages of the API are shown in the language of the app: validation errors, such as an SMTP sender that is not an email address, the warning about a domain linked by hand to a source without recent reports, and the labels and help texts of the DNS provider fields. Errors in the API carry `key` and `params` next to the English `message`, and source links carry `warning_code` and `warning_params`.
- A wrong password on the sign-in page shows how many attempts were made out of those allowed, and that the account is locked once they are used up, instead of a generic error; each wrong password counts once.
- The title of the sign-up page shown when registration is closed is translated in Italian.
- Switches take the organization's brand colour when they are on, instead of always green.

### Security

- **High**: IMAP sources connected to any host and port, including private addresses and the containers of the stack, and their connection tests and errors showed what the remote service answered, so an organization administrator could probe the internal network. They now refuse addresses that are not public, wait for an IMAP greeting and report connection failures without what another kind of service sent ([GHSA-8fc5-35fm-m34g](https://github.com/rualens/rualens/security/advisories/GHSA-8fc5-35fm-m34g)).
- **Medium**: The address check of webhooks, DNS provider calls and MTA-STS fetches accepted special-use ranges, including the documentation range of the Compose stack's `actions` network, so those requests could reach the API and Zitadel. Every range of the IANA special-purpose registries that is not globally reachable is now refused, as are NAT64 addresses embedding a refused IPv4 address ([GHSA-7pmq-g68m-p9qj](https://github.com/rualens/rualens/security/advisories/GHSA-7pmq-g68m-p9qj)).
- **Medium**: A crafted report archive or email could expand to an unbounded amount of memory, and IMAP sources downloaded messages of any size. An input may now expand to 128 MiB and 1000 entries or attachments across its nesting levels, beyond which it is refused as invalid, and IMAP messages larger than 64 MiB are skipped without being downloaded ([GHSA-8vfg-h97m-c78w](https://github.com/rualens/rualens/security/advisories/GHSA-8vfg-h97m-c78w)).

## [0.10.0] - 2026-12-12

### Added

- The DNS checks flag a domain with no MX host and no mail passing DMARC in the last 30 days as parked, and suggest its records: `v=spf1 -all`, a DMARC policy of reject and a null MX; the SPF and DMARC records can be applied through a connected DNS provider. The domain's DNS tab shows its MX records.
- The DNS checks warn when `sp=` is weaker than `p=`, flag invalid `sp=` and `np=` values, and suggest `np=reject` when subdomains that do not exist are not rejected yet.
- The DKIM card shows since when each selector's key is published and when reports first and last showed the selector. The new DKIM key rotation alert, also used by the DNS checks, flags a key unchanged for more than 12 months and a selector missing from reports for 30 days while its key is still published; both thresholds can be changed in its rule.
- The charts of the dashboard and of a domain mark the DNS changes of the period and, in the brand color, the steps of the DMARC policy, whether applied through RuaLens or by hand; the tooltip of a day describes them. The new `GET /orgs/{orgID}/dns-changes` lists the changes of a period.
- Slack, Microsoft Teams and Discord notification channels post each alert, opened and resolved, as a message formatted for the service and written in the channel's language, with a test button like the other channels. Their incoming webhook URL is stored encrypted and never shown again.

## [0.9.0] - 2026-12-12

### Added

- Organization admins connect the accounts of their DNS providers, starting with Cloudflare and Amazon Route 53, in the new DNS providers page. RuaLens checks the credentials by listing the zones of the account before saving them, encrypted, and shows which domains each connection serves; the domain list carries the connection of each domain.
- When a connected DNS provider serves a record's zone, the suggested fixes of the DNS checks offer Apply: RuaLens shows the old and the new record, checks the domain again, and changes only that record at the provider after confirmation, refusing when the record changed there in the meantime. Each change is in the audit log. The checks now also suggest a TLS-RPT record sending reports to the DMARC report address, a valid MTA-STS id, and the authorization record of an external report destination.
- The guided policy rollout publishes its next DMARC record through the connected DNS provider after confirmation; a step that is not safe yet needs a second confirmation. Changes made through a DNS provider show at once in the DNS history of the domain, and the time at the new rollout step counts from them.
- Organization admins add up to 1000 domains at once, pasted or from a CSV file, and see which lines failed and why. Given the address reports go to, RuaLens lists the DMARC record of each domain and, for an address outside the domain, the authorization record of the destination; it can publish them through the connected DNS providers, adding the address to the `rua` tag of records already published without changing their policy. The Sources API returns the address of each mailbox.
- A domain without reports shows its onboarding on its page: the DMARC record, whether a source reads its `rua` address, whether external destinations accept the reports, the source fetching them, and the first report, with what to fix. The new First report missing alert fires when no report arrived some days after a domain was added (three by default) and lists the likely causes.
- DNS providers now include Azure DNS, Google Cloud DNS, Oracle Cloud Infrastructure DNS, Alibaba Cloud DNS, Tencent Cloud DNSPod, Huawei Cloud DNS, OpenStack Designate and Exoscale; Alibaba, Tencent and Huawei connections take their zones by hand. Connections to private, loopback and link-local addresses are refused unless `RUALENS_DNS_ALLOW_PRIVATE` is true, and every call to a provider times out after a minute.
- DNS providers now include the managed DNS services Akamai Edge DNS, IBM NS1 Connect, Constellix, DNS Made Easy, ClouDNS, Bunny DNS, Gcore, easyDNS, LuaDNS, DNSimple and deSEC; DNS Made Easy, Gcore, easyDNS and DNSimple connections take their zones by hand.
- DNS providers now include the DNS of the hosting providers OVHcloud, Hetzner, DigitalOcean, Akamai Cloud (Linode), Vultr, Scaleway, IONOS, Infomaniak, netcup, Hostinger, TransIP, LeaseWeb, DreamHost, Netlify and Vercel; OVHcloud, DigitalOcean, Scaleway, Infomaniak, netcup and Vercel connections take their zones by hand.
- DNS providers now include the registrars Gandi, Porkbun, Name.com, NameSilo, INWX, Spaceship, Domeneshop, Loopia, Mythic Beasts, GoDaddy and Namecheap, whose forms state the limits GoDaddy and Namecheap put on their APIs; Gandi, NameSilo, INWX, Spaceship, Loopia, Mythic Beasts, GoDaddy and Namecheap connections take their zones by hand.
- DNS providers now include DNS servers and control panels run in house: RFC 2136 dynamic updates with TSIG (BIND, Knot, PowerDNS, Windows DNS), the PowerDNS API, BlueCat Address Manager, Mail-in-a-Box, cPanel, Plesk, DirectAdmin and ISPConfig; RFC 2136, BlueCat and DirectAdmin connections take their zones by hand. A server on a private network needs `RUALENS_DNS_ALLOW_PRIVATE` set to true.

### Fixed

- The alert evaluation of an organization deleted after it was queued no longer fails and retries until it shows among the failed tasks of the Status tab.

## [0.8.0] - 2026-12-08

### Added

- Instance administrators manage the settings shared by every organization, in the new Instance page. The user whose verified email is `RUALENS_ADMIN_EMAIL` is always one, and can add others among the users who have signed in. Their changes are in the instance's own audit log.
- Instance administrators set the SMTP server in the Instance page and send a test email to check it. When `RUALENS_SMTP_HOST` is set, the SMTP settings come from the environment, as before, and the page shows them read-only. Saved settings apply to the API and worker within 30 seconds, without a restart.
- Instance administrators set the Google OAuth client and the Microsoft Entra ID app of the mailbox connectors in the Instance page, which shows the redirect URI to register. Gmail and Microsoft 365 sources become available as soon as their app is saved, without a restart. When `RUALENS_GOOGLE_CLIENT_ID` or `RUALENS_MICROSOFT_CLIENT_ID` is set, that app comes from the environment and is read-only in the page.
- Instance administrators choose, in the General tab of the Instance page, who can create organizations (everyone, instance administrators only, or nobody), the default language of emails, the retention of new organizations and the maximum upload size. Each setting is read-only there while its variables are set: `RUALENS_ALLOW_ORG_CREATION`, which now also takes `everyone`, `admins` and `nobody`, `RUALENS_DEFAULT_LOCALE`, `RUALENS_RETENTION_*_DAYS` and `RUALENS_MAX_UPLOAD_MB`.
- The user menu shows the running version. Once a day the scheduler asks GitHub for the latest release, sending nothing about the instance, and instance administrators see a notice, which they can dismiss, when a newer stable release exists, with a link to its changelog on https://www.rualens.app. `RUALENS_UPDATE_CHECK=false` turns the check off.
- A Status tab in the Instance page shows whether the API, worker and scheduler run, from heartbeats each process sends every 30 seconds, the task queues with their failed tasks, the versions of the app, the UI and the database schema, and the mailbox sources of every organization with their last success and error, failing ones first. The Instance item of the menu carries a mark when something is down or needs updating.
- Zitadel's own emails, such as email verification and password reset, and its console use the RuaLens colours and symbol, without "Powered by ZITADEL": `bootstrap` sets and activates the instance label policy, once per version of the branding.
- The sign-in, sign-up, password reset and MFA pages are the RuaLens login (`ghcr.io/rualens/rualens-login`), a fork of Zitadel's login restyled like the app, in light and dark mode and in every language Zitadel offers. Authenticator apps list new one-time passwords under "RuaLens".
- Instance administrators choose who can sign up on the login page, in Instance > General: anyone (as before), only invited email addresses and members of mapped identity provider groups, or nobody, when accounts are created in the Zitadel console. Zitadel asks RuaLens before it creates an account, so the choice also covers the first sign-in with Google, Microsoft or another provider. `RUALENS_REGISTRATION` sets it from the environment.
- The administrator of the bundled Zitadel, the `RUALENS_ADMIN_EMAIL` user, can open the Zitadel console from Instance > General, to create accounts and reset passwords or MFA. A warning first lists what can be changed there safely and what must not be touched.

### Changed

- The Compose file no longer sets `RUALENS_ALLOW_ORG_CREATION` to `true` by default, so organization creation can be chosen in the app; an `.env` that sets it keeps it fixed.
- The deployment guide and the webhook and API token guides moved to https://docs.rualens.app; `.env.example`, the Compose files and `setup.sh` link to its pages. The repository keeps the contributor documentation (architecture, development, translations, brand).
- The Zitadel version comes with each RuaLens release, as the login is built for it: `ZITADEL_VERSION` is no longer read and can be removed from `.env`. A stack whose `ZITADEL_VERSION` was raised above v4.19.5 must wait for a RuaLens release with that Zitadel version, since Zitadel cannot go back to an older one.

### Fixed

- After the public URL of an existing stack changes, such as a switch from HTTP to HTTPS, sign-in no longer goes to the old login address: `bootstrap` updates the login URL Zitadel stored when it created its instance.

### Security

- The login runs Next.js 16.4.6. The Zitadel login image used until now ships Next.js 16.3.6, which has critical remote code execution vulnerabilities in image optimization and `use cache`.

## [0.7.0] - 2026-12-07

### Added

- The API is described by an OpenAPI 3.1 document, served without authentication at `GET /api/v1/openapi.yaml`. It gives each operation's parameters, bodies, responses and errors, the minimum role it needs, and whether API tokens may call it. Unlike the rest of RuaLens, the document is licensed under MIT-0, so clients can be generated from it freely.
- The Sources page, the notification channels, the webhook form, group mappings and API tokens link to their pages on https://docs.rualens.app, which open in a new tab. API tokens linked to a file on GitHub before.

### Fixed

- Creating an organization with `POST /api/v1/orgs` returns its default period and first day of the week as stored, instead of empty values.
- RuaLens works behind a reverse proxy that terminates TLS: with `PROXY_TLS=external` the bundled proxy serves both sites over plain HTTP on `PROXY_HTTP_PORT` while the public URLs stay `https://`. The previous instructions looped on redirects to HTTPS. `PROXY_TRUSTED_PROXIES` sets which proxies may send `X-Forwarded-*` headers.
- A stack restored from a backup of its databases but not of the `zitadel-bootstrap` volume no longer waits forever: `bootstrap` stops with an error that names the volume to restore. The deployment guide lists that volume, and `caddy-data`, in the backups, with restore commands.

## [0.6.1] - 2026-12-06

### Security

- The ui image upgrades its Alpine packages when it is built, which brings fixes for BusyBox (CVE-2026-140044) and OpenSSL (CVE-2026-107494, CVE-2026-124709) that the Caddy base image does not have yet.

## [0.6.0] - 2026-11-24

### Added

- Organizations can set a logo (PNG, JPEG or SVG up to 512 KB) and a brand colour. Owners and admins change them, and changes are written to the audit log. SVG logos are sanitized, and logos are served with a restrictive content security policy.
- Sources can delete every processed message once its reports are stored (`delete_processed`), so a mailbox used only for DMARC reports stays empty. Unreadable reports and messages whose import failed stay in place.
- RuaLens tells which source receives the reports of each domain: from the reports that arrived, from the `rua` address of the domain's DMARC record, or from a list of domains set on the source by hand for aliases and forwards. The sources and domains APIs return these links, and a domain linked by hand that receives no reports is flagged.
- New failing sender alerts and their webhook payloads include the DKIM and SPF results of the failing messages: the authenticated domain, the result, whether it aligns with the From domain, and how many messages.
- The API filters lists and statistics by several domains at once: `domain_id` can repeat or list IDs separated by commas.
- Approve a reverse DNS group at once: every server whose reverse DNS is that domain or a subdomain of it counts as approved, including servers seen later (`ptr_domain` in the approved senders API).
- `GET /orgs/{orgID}/senders/{key}` returns a sender with the domains it sent as and the DKIM (with selector) and SPF results receivers reported for its mail, each marked aligned or not.
- The domain list API returns each domain's DMARC policy at the last DNS check, when that check ran, and its messages per day over the last 30 days.
- The aggregate reports API sorts by date, domain, reporter, messages, failed messages or pass rate (`sort`), keeps only reports with failures (`failing=true`, also in the CSV export), and tells for each record whether an approved sender covers it.
- The UI is translatable: its text comes from catalogs under `ui/src/locales`, numbers and dates follow the language, and the user menu picks the language, saved to the account. English is the only language for now; `docs/translations.md` explains how to add one.
- DNS findings carry a stable `code` and `params` next to their message, and rollout blockers carry `params`, so clients can translate them. SPF findings from an included record name it in `term`.
- The dashboard and the aggregate, failure and TLS report pages are translatable, including the "Needs attention" items, failure causes and sender kinds.
- The domain, sender, source and alert pages are translatable, including DNS findings, rollout blockers, sender failure explanations and alert summaries, which the UI builds from their codes and falls back to the English text of the API.
- The whole UI is translatable, including settings, the audit log and its actions, report import and the welcome page.
- Notification emails are translatable: their text comes from catalogs in `core/internal/notify/locales`, with dates and numbers formatted for the language. Invitations are written in the inviter's language, and alerts and digests in the `language` of their email channel (default `RUALENS_DEFAULT_LOCALE`), set in the channel form. Alert summaries in emails follow the language too; webhook payloads stay in English.
- Italian translation of the UI and of notification emails, with a glossary of fixed terms in `docs/translations.md`.
- Users can choose their language: `GET /me` returns `locale` and `PATCH /me` sets it, or clears it with `null` to follow the browser. `RUALENS_DEFAULT_LOCALE` (default `en`) sets the language of emails to users who have not chosen one.
- Redesigned the welcome page: full screen, with who sent each invitation and when it expires, each organization's role and number of domains, and a new organization opening on its getting started steps.
- `GET /me` names who sent each pending invitation and when it expires (`invited_by`, `expires_at`), and counts the domains of each organization (`domains`).
- Redesigned failure and TLS reports. Failure reports show their verdict and what the receiver did with the message, and their detail the DKIM and SPF results and the original headers, folded. The TLS page compares sessions and success with the previous period and highlights reports with failures; a report's detail says when no session failed and opens the original JSON in a viewer, as aggregate reports do with their XML.
- Failure reports tell the likely cause of the failure (`verdict`: misconfigured, forwarding, spoofing or unverified), as the senders page classifies failing mail, in the API and the CSV export. A report's detail lists the DKIM and SPF results of its Authentication-Results header, each marked aligned or not with the From domain.
- New failing sender alerts name the sender the IP belongs to (`sender_key`), as grouped on the senders page, so the sender can be opened from the alert.
- Alerts record each notification sent for them, with the time and the channels it went to, returned by the alerts API and by the new `GET /orgs/{orgID}/alerts/{alertID}`. Links in alert emails and webhooks open the alert itself.
- Alerts can be searched by text: `q` on the alerts API matches their summary and details, such as an IP, a domain or a source, and the Alerts page has a search field.
- Sources return the account a Microsoft 365 or Gmail mailbox was connected as, and how many reports each source imported. Microsoft 365 sources now also ask for the User.Read permission, to read the signed-in account; existing sources show it after a reconnect.
- IMAP folder paths can be separated by `/` on every server, also those whose folders are separated by `.`, such as `INBOX/DMARC/Processed`.
- Organizations have a default period for their pages and a first day of the week, set with `PATCH /orgs/{orgID}` (`default_period`, `week_start`).
- Invitations expire after 7 days; inviting the same address again or resending the email renews them. The member list shows who sent each invitation and when it expires, and the invitation email says how long it is valid.

### Changed

- New sources are checked once a day by default instead of every 15 minutes.
- New organizations keep every kind of data for one year by default instead of forever: each `RUALENS_RETENTION_*_DAYS` variable now defaults to `365`, and `0` still keeps data forever. Existing organizations keep their settings.
- The new failing sender alert ignores approved senders: mail an IP sends for a domain it is approved for, by provider, IP range or reverse DNS domain, no longer raises it.
- New RuaLens logo, a chameleon's eye, in the app, the favicon (SVG, ICO and Apple touch icon), notification emails and the README. The logo files and usage guidelines are in `docs/brand`.
- New look: a neutral grey canvas with white panels, black and white for actions and green, red and amber only for data and status, a redesigned dark theme, and the Geist and Geist Mono fonts, now bundled instead of relying on system fonts.
- Dialogs, menus and controls are rebuilt on accessible components (focus trap, Escape, focus return): dialogs open as full-height sheets on phones, touch targets are at least 44 px, pass-rate meters are colored by threshold, status pills use soft backgrounds, and loading shows placeholders instead of spinners.
- Charts are restyled: the DMARC pass rate is drawn in the brand color over a faded area with DKIM and SPF as neutral lines, failed messages stand out in red on grey volume bars, the grid is lighter, and tooltips open on tap on touch screens.
- Lists share one table and toolbar: search on the left, and filters then segments with their counts on the right, sortable columns on domains and senders, a header that stays visible while scrolling, a choice of page size, and rows that turn into cards on phones instead of scrolling sideways. Long values show in full on tap.
- New app shell: a floating sidebar with grouped pages that collapses to icons and remembers it, the organization switcher at its top and the user menu and a documentation link at its bottom. Phones get a top bar with the menu, search and account, and the sidebar opens as a drawer. Dialogs, menus and the drawer close when you navigate, including with the back button. Upload moves out of the navigation and stays reachable from search.
- Period and domain filters are pills shared across pages and kept in the link: presets (7, 30 or 90 days, this month, last month, 12 months) or a custom range on a calendar, and one or more domains. Detail pages show a breadcrumb, a back link on phones. On phones, lists get a sticky bar with sort and a Filters sheet, and secondary actions such as Export CSV move into a menu.
- A command palette (⌘K or Ctrl+K, or the sidebar search) finds pages, domains and senders and runs actions: import reports, add a domain or a source, switch theme. `/` focuses the page's search field, or opens the palette. Uploading reports moves from its own page to an Import reports dialog, opened from Aggregate reports, Sources and the palette; `/upload` opens it.
- The dashboard opens on what needs attention: the open alerts, as on the Alerts page, and notes that explain the figures, or nothing when there is nothing to review. Five KPIs show the change from the previous period; the pass rate chart switches between DMARC, DKIM and SPF with the previous period dashed; domains are listed from the highest pass rate down with their status and top senders are grouped by sender. A new organization sees a Get started checklist.
- The senders page shows a summary with changes from the previous period, All / Needs review / Passing / Approved segments, one status per sender (Passing, Forwarding, Unverified, Misconfigured or Spoofing) and a separate Approved chip. A sender opens in a drawer with its IPs, reverse DNS and network, the DKIM and SPF domains and results reported for its mail, the domains it sent as, and why it fails. Approving explains what is approved, for which domains and what changes; spoofing senders can only be approved from the drawer, after a warning. Known providers and services show their logo.
- Domains are listed from the highest pass rate down, with their DMARC policy, a 30-day pass rate trend and a status (Healthy, Low pass rate, No recent reports, No connected source); subdomains without a record of their own show the parent whose policy applies. A domain's page opens on a health strip for DMARC, SPF, DKIM, MTA-STS and BIMI, with Overview, DNS records, Senders, Reports and History tabs. The overview shows KPIs against the previous period, the pass rate with DNS changes, the findings and the policy rollout as a stepper, first while it is incomplete or at risk. Every DMARC tag is explained in a table that also shows what applies to tags left out, the SPF record shares a card with its DNS lookups, every DNS record shown in full can be copied, DKIM keys included, and a domain without a source offers to add one or to link it to an existing source.
- Aggregate reports sort by any column and filter those with failures. A report shows three KPIs, the reporter and the published policy with a link to the domain, and records with the sender's status, receiver overrides, unaligned results and unsigned mail. View XML opens the original report, highlighted and with who sent it and for which period, with Copy and Download.
- Sources are cards showing the provider, the folder and what happens to messages after import, the last and next check, the reports imported and the linked domains. One form adds and edits every kind of source, with the account a Microsoft 365 or Gmail source is connected as, the detected domains and the ones linked by hand, folder presets, the check interval and the after-import options, including deleting processed messages. A new source reads the inbox once a day, marks messages as read and moves reports to Inbox / DMARC / Processed.
- Alerts are listed with Open, Resolved and All segments, a type filter, and an icon and color by severity. An alert opens in a drawer that says what happened, shows the evidence (the sender's IP, network and DKIM and SPF results, the pass rate against the previous week, the last report, the DNS record change, the source error), the rule and its thresholds with a link to edit it, and a timeline of when it opened, was notified and resolved. Its main action opens the exact sender, domain, DNS history, source or TLS reports.
- Settings are split into tabs kept in the link: General, Members, Groups & tokens, Notifications, Alert rules, Data & privacy, Audit log and Danger zone. The organization's logo shows in the sidebar and its brand colour in the charts, with presets, a custom colour and a preview of the pass rate chart; its default period and first day of the week apply to every page. Members show their role with an icon and pending invitations who sent them and when they expire, with Resend and Revoke. API tokens show a curl example once created, webhook channels generate a signing secret, email recipients are entered as chips, alert rules switch on and off and are edited in a drawer, and retention offers 60 days and 10 years. Deleting the organization asks to type its name, and the audit log moves to its tab.

### Fixed

- Renaming or deleting an organization is now written to the audit log.

## [0.5.0] - 2026-11-14

### Added

- Data retention: each organization can limit how long it keeps aggregate reports, failure reports, original payloads and daily statistics (`/settings/retention`, owners only), and a daily job deletes what has expired. `RUALENS_RETENTION_*` set the defaults for new organizations; data is kept forever unless a limit is set.
- Failure report redaction: with `forensic_redaction` on (`/settings/privacy`, owners only), failure reports are stored with the local part of addresses masked and without display names, subject, body or headers other than the authentication and routing ones; turning it on also redacts the reports already stored. It is on by default for new organizations, and failure reports carry `redacted`.
- CSV export: `format=csv` on `/reports` (one row per record), `/senders` and `/forensic` returns the same selection as a CSV download, streamed and without pagination. Cells that a spreadsheet would run as a formula are escaped.
- API tokens: admins and owners create tokens (`/api-tokens`) that call the API of their organization with a viewer or admin role, optionally until an expiry date; they cannot manage people, tokens or the organization. See `docs/api-tokens.md`.
- Settings: owners set data retention and failure report redaction in the new Data retention and Privacy sections, which show the oldest data kept and the progress of redacting stored reports; failure report pages mark redacted reports and masked fields, and reports whose original was deleted say so.
- Export CSV buttons on the aggregate reports, senders and failure reports pages download the current selection, with its filters.
- Settings: admins and owners list, create and revoke API tokens; a new token is shown once with a copy button.
- Audit log of the changes made in each organization, by users and API tokens, at `/audit-log` for admins; kept a year by default (`RUALENS_RETENTION_AUDIT_DAYS`).
- Settings: admins and owners browse the audit log (Settings → Audit log), filtered by actor, action and dates, with each event's details; owners set how long it is kept.
- SMTP TLS reports (RFC 8460) are ingested from uploads and every source: `/tls-reports` lists them with their policies and failure details, `/stats/tls` gives the success rate over time and failures by result type and MX host, and a new `tls_failures` alert rule fires when too many TLS sessions to a domain fail. Retention applies to them like aggregate reports.
- TLS reports page: TLS success rate over time, failures by result and MX host, and the reports with their policies and failure details. Domain pages show a TLS card next to the MTA-STS check, with a hint when the TLS-RPT record does not send reports to a connected mailbox; the upload page accepts TLS report JSON; the TLS failures alert rule can be set in the settings.

### Fixed

- Migrations are serialized with a PostgreSQL advisory lock, so the api, worker and scheduler starting together with `RUALENS_AUTO_MIGRATE` no longer fail applying the same migration twice.

## [0.4.0] - 2026-11-14

### Added

- Domain page: a policy rollout guide with the steps from monitoring to reject, the time at the current step, readiness for the next one with the pass rate of approved senders, the blockers with links to the senders behind them, and the DMARC record to publish next with a copy button and a note once DNS shows it.
- Failure causes in the UI: the dashboard splits failing mail into spoofing, misconfiguration, forwarding and unverified senders; each sender on the Senders page shows its main cause and, when expanded, why it fails and what to do, with suggested records to copy; DNS findings show the corrected record when the fix is mechanical.
- Failure explanations: `/senders` explains what fails for each sender, why and what to do: the DKIM setup with a link to the provider's guide and the SPF record with the provider's include for misconfigured senders, how to check an unknown sender, and why forwarding usually needs no action. DNS findings with a mechanical fix carry the corrected record (`fix`), e.g. SPF with `~all` instead of `+all`, without duplicate includes or `all` mechanisms, or DMARC with a valid `p`.
- Guided policy rollout: `GET /orgs/{orgID}/domains/{domainID}/rollout` places a domain on the steps from `p=none` through `quarantine` at `pct` 25, 50 and 100 to `reject`, with the time at the current step, readiness for the next one (14 days at the step, approved senders passing for 98% of their mail, few legitimate-looking failures from unapproved senders), the blockers in plain language and the DMARC record to publish next. A new `rollout_ready` alert fires when a domain is ready for its next step.
- Domain page: DKIM keys of each selector with key type, size and findings, where admins add and remove selectors; the MTA-STS policy and TLS-RPT record; and the BIMI record with a preview of the logo and the certificate expiry.
- Failure classification: mail failing DMARC is split into misconfiguration (approved senders, or known providers authenticating for their own domain only), forwarding (forwarded or mailing list mail, forwarding services) and spoofing (unknown servers passing neither DKIM nor SPF). `/stats/summary`, `/stats/sources` and `/senders` return the split. The `daily_stats` rollup now records whether DKIM and SPF passed unaligned and the override reason, and is rebuilt from the stored records on upgrade.
- BIMI checks: the DNS check looks up `default._bimi`, fetches the logo and certificate (public addresses only), and flags a DMARC policy too weak for BIMI, logos that are not square SVG Tiny PS or exceed 32 KB, and missing, expired or soon expiring VMC/CMC certificates. The record is part of the DNS change history and alert.
- Senders page: the services and servers sending as your domains, grouped by provider, reverse DNS domain or network, with volume, pass rate, alignment and approval state. Unapproved senders failing DMARC are highlighted, each sender expands to its IP addresses, and admins approve providers, IP addresses or ranges for all domains or one.
- MTA-STS and TLS-RPT checks: the DNS check looks up `_mta-sts` and `_smtp._tls`, fetches the policy over HTTPS (public addresses only, no redirects), and flags testing mode, short `max_age`, MX hosts the policy does not cover and invalid report destinations. Both records are part of the DNS change history and alert.
- Sender inventory: `GET /orgs/{orgID}/senders` groups the servers sending as the organization's domains by known provider, reverse DNS domain or network, with volume, pass and alignment rates, first and last seen. Admins approve legitimate senders by provider or IP range, for one domain or all (`/approved-senders`).
- Domain page: SPF lookups against the limits of 10 DNS lookups and 2 void lookups, with the collapsible tree of includes, each record's lookups and findings, and an estimate of the includes receivers reach only after the limit.
- Known sending providers: source IPs are matched to a catalog of services such as Google Workspace, Microsoft 365, Amazon SES, SendGrid or Mailchimp by reverse DNS and network, the dashboard's top sources show the provider, and `/stats/sources` returns it. The catalog (`core/internal/providers/catalog.json`) is open to contributions.
- DKIM key checks: the DNS check covers the selectors seen in the domain's reports of the last 90 days and selectors added by hand (`/domains/{domainID}/dkim-selectors`), flagging missing or revoked keys, RSA keys under 1024 or 2048 bits, test mode and syntax errors. Keys are part of the DNS change history and alert.
- The DNS check flags `rua` and `ruf` addresses in another domain that has not authorized the reports with a `_report._dmarc` record (RFC 7489 §7.1), naming the record to publish.
- SPF analysis: `GET /orgs/{orgID}/domains/{domainID}/spf` resolves includes, redirects and the `a`, `mx` and `exists` terms, and returns the include tree with the DNS lookups against the limit of 10, void lookups against the limit of 2, loops and duplicate includes. The DNS check now counts lookups across nested includes and shows the findings of included records.
- Domain page: a change history of the DNS records with the lines added and removed by each change, and dashed markers for the changes on the pass rate chart.
- DNS record change history: `GET /orgs/{orgID}/domains/{domainID}/dns/history` lists each change of a domain's tracked records with the previous and new values, filtered by `type` and paged with `before`. Snapshots and the DNS change alert now support any record type, and records with a name such as DKIM selectors.
- Domain page, opened from the Domains list or the search: current DMARC policy, volume and pass rate of the last 30 days, the daily pass rates, and the DNS check that used to open in a dialog.

## [0.3.0] - 2026-11-13

### Added

- Gmail connector: sources read a Gmail label through the Gmail API, authorized with OAuth (`RUALENS_GOOGLE_*`), with incremental sync and the same move, mark as read and delete options as the other sources.
- Microsoft 365 connector: sources read a user or shared mailbox through Microsoft Graph, authorized with OAuth (`RUALENS_MICROSOFT_*`), with incremental sync and an optional folder to move processed messages to.
- Sources page: an "Add source" menu offers Gmail and Microsoft 365 when they are configured, with sign-in through Google or Microsoft, and sources whose authorization expired or was revoked show a "Reconnect" button.
- Mailbox sources can mark every processed message as read (`mark_read`), so the mailbox shows what was handled, and delete messages without any report (`delete_non_reports`). Messages with a report that cannot be read are always kept.
- Source dialogs: "After processing" options to mark processed messages as read and delete messages without reports; the Sources list shows the active options.
- Direct sign-in with Entra ID: the profile is read from the access token when userinfo does not accept it, `preferred_username` or `upn` is used when there is no `email` claim, and `RUALENS_OIDC_TRUST_EMAIL` trusts emails from providers that do not send `email_verified`. Setup guides for Entra ID and Keycloak.
- The Compose stack can run without Zitadel, signing in with an external OIDC provider: `setup.sh --external-idp` (or its new prompt) enables `compose.external-idp.yml` through `COMPOSE_FILE`. The Zitadel database is created only when a Zitadel password is set.
- Sign-in with Google, Microsoft or any OIDC provider on the bundled Zitadel login page: `bootstrap` provisions the providers from `RUALENS_IDP_*`, creates users on their first sign-in and links existing ones by email; `RUALENS_IDP_ONLY` hides the password form.
- Role mapping from identity provider groups: owners map groups to organization roles (`/group-mappings` API), and memberships follow the groups read from `RUALENS_OIDC_GROUPS_CLAIM` at sign-in. Manual memberships and the last owner are never changed.
- Settings: a "Group mappings" section lists the groups mapped to roles (editable by owners), and the members list marks memberships that come from a group, which cannot be edited by hand.
- Groups from Google, Microsoft or any provider of the bundled Zitadel reach the group role mappings: `bootstrap` installs Zitadel actions that forward each external sign-in to the API, which adds the user's groups to the tokens Zitadel issues. Compose connects Zitadel and the API through a dedicated `actions` network.
- HTTPS with your own certificate (`PROXY_TLS=custom`, files in `deploy/certs`) or one signed by a local certificate authority (`PROXY_TLS=internal`), besides Let's Encrypt. The HTTPS port is published from `PROXY_HTTPS_PORT`, so no override file is needed.

### Changed

- Mailbox sources with a folder to move processed messages to now move only messages that contain a report; other messages stay in place.

### Fixed

- Changing the URL of the bundled Zitadel (e.g. moving to HTTPS) no longer turns existing users into new users without organizations: `bootstrap` moves the users it finds in Zitadel to the new issuer, merging accounts created in the meantime.
- Plain HTTP requests to the HTTPS port are redirected to HTTPS, so signing in with an identity provider through Zitadel works on HTTPS `*.localhost` URLs.

## [0.2.0] - 2026-11-13

### Added

- Outgoing email through SMTP (`RUALENS_SMTP_*`), delivered by the worker with retries, and a `send-test-email` command to check the settings.
- Invitation emails, sent when someone is invited to an organization, and a button to resend them from the settings (at most once every 10 minutes per invitation).
- Notification settings: email and webhook channels with a test button and delivery status, and alert rules with their thresholds and channels.
- Alerts, evaluated every hour (`RUALENS_ALERT_INTERVAL`), with per-organization rules and thresholds. Channels are notified when an alert opens and when it resolves.
- New failing sender alert: an IP not seen in the previous 30 days sends mail failing DMARC.
- Pass rate drop alert: a domain's DMARC pass rate falls at least 10 points below its average of the previous week.
- Missing reports alert: a domain that received aggregate reports gets none for 3 days.
- Source failure alert: a report source has been failing for 24 hours, e.g. an IMAP mailbox with expired credentials. Sources now report when they last fetched successfully.
- DNS record change alert: the DMARC or SPF record of a domain changes, appears or disappears. Records are checked every 6 hours (`RUALENS_DNS_CHECK_INTERVAL`) and each change is kept, as the base of a future change history.
- Alerts page listing open and resolved alerts, filtered by state and type, with the number of open alerts in the navigation and the top bar.
- Weekly digest email on Mondays, sent to the email channels that opt in: volume, DMARC pass rate and trend, top failing sources and open alerts.
- Container images for amd64 and arm64 published to `ghcr.io/rualens/rualens-core` and `ghcr.io/rualens/rualens-ui` on each release, tagged with the version (`0.2.0`), the minor series (`0.2`) and `latest`.

### Security

- Build with Go 1.27.4, which fixes a crash of the HTTP server (GO-2026-6859).
- Update go-jose to 4.1.6, which fixes a denial of service through crafted RSA keys in the identity provider's JWKS (CVE-2026-116587).

## [0.1.0] - 2026-11-10

### Added

- Parsing of DMARC aggregate reports (RFC 7489 and DMARCbis) and failure reports (RFC 6591), from raw XML, `.gz`/`.zip` archives or whole emails.
- Report ingestion from IMAP mailboxes, with scheduled fetching, optional move of processed messages, and per-source encrypted credentials.
- Report upload from the web UI.
- Deduplication of reports and daily statistics rollup.
- Reverse DNS and optional GeoIP/ASN enrichment of source IPs.
- DMARC and SPF DNS record checks.
- Organizations with owner, admin and viewer roles, and invitations.
- OIDC authentication, with automatic provisioning of the bundled Zitadel instance.
- Web UI with dashboard, report explorer, failure reports, domains, sources, upload and organization settings, in light and dark themes.
- Docker Compose stack with Caddy, PostgreSQL, Valkey and Zitadel.
- Fixed top bar with organization breadcrumb switcher, search (Cmd/Ctrl+K) over pages, domains and reporters, and a user menu with theme (system, light, dark), language and sign out.

[Unreleased]: https://github.com/rualens/rualens/compare/v0.12.0...HEAD
[0.12.0]: https://github.com/rualens/rualens/releases/tag/v0.12.0
[0.11.0]: https://github.com/rualens/rualens/releases/tag/v0.11.0
[0.10.0]: https://github.com/rualens/rualens/releases/tag/v0.10.0
[0.9.0]: https://github.com/rualens/rualens/releases/tag/v0.9.0
[0.8.0]: https://github.com/rualens/rualens/releases/tag/v0.8.0
[0.7.0]: https://github.com/rualens/rualens/releases/tag/v0.7.0
[0.6.1]: https://github.com/rualens/rualens/releases/tag/v0.6.1
[0.6.0]: https://github.com/rualens/rualens/releases/tag/v0.6.0
[0.5.0]: https://github.com/rualens/rualens/releases/tag/v0.5.0
[0.4.0]: https://github.com/rualens/rualens/releases/tag/v0.4.0
[0.3.0]: https://github.com/rualens/rualens/releases/tag/v0.3.0
[0.2.0]: https://github.com/rualens/rualens/releases/tag/v0.2.0
[0.1.0]: https://github.com/rualens/rualens/releases/tag/v0.1.0
