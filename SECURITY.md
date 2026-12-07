# Security policy

## Reporting a vulnerability

Please do not open public issues for security problems. Report them privately with
[Report a vulnerability](https://github.com/rualens/rualens/security/advisories/new) on the repository's Security tab.

Include the affected version, steps to reproduce and the impact you expect. You will receive an acknowledgement
within a few days. Please give us reasonable time to release a fix before any public disclosure.

## Scope

- The code in this repository and the images published from it (`ghcr.io/rualens/rualens-core` and
  `ghcr.io/rualens/rualens-ui`).
- The Docker Compose stack in `deploy/` and its default configuration.
- The documentation site (https://docs.rualens.app) and the public demo (https://demo.rualens.app).

Vulnerabilities in the components the stack bundles, such as Zitadel, PostgreSQL, Valkey or Caddy, belong to their
projects. Report them here only when the way RuaLens configures or uses them makes the problem exploitable.

## Supported versions

Until v1.0, only the latest release receives security fixes. They ship as patch releases, listed under **Security**
in the [changelog](CHANGELOG.md) and in the release notes.
