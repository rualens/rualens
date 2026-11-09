# Contributing to RuaLens

Thanks for your interest in RuaLens! Bug reports, ideas and pull requests are welcome.

## Before you start

- For anything larger than a small fix, open an issue first so we can agree on the approach.
- Security problems must not be reported in public issues; see [SECURITY.md](SECURITY.md).

## Development setup

See [docs/development.md](docs/development.md).

## Pull requests

- Keep each pull request focused on one change, and include tests for parser and API changes.
- Run `make lint test` in `core/` and `pnpm lint && pnpm build` in `ui/`.
- Use [Conventional Commits](https://www.conventionalcommits.org/) for commit messages, for example `feat(core): add Gmail connector` or `fix(ui): keep filters when paginating`.
- Add a line under `## [Unreleased]` in [CHANGELOG.md](CHANGELOG.md) for user-visible changes.
- Sample reports in tests must not contain real personal data or real third-party domains; use `example.com` and documentation IP ranges (RFC 5737 / RFC 3849).

## License

By contributing, you agree that your contributions are licensed under the [AGPL-3.0](LICENSE).
