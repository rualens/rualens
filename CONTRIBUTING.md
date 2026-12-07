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

RuaLens is licensed under the [AGPL-3.0](LICENSE), except the OpenAPI specification (`core/internal/api/openapi.yaml`), which is licensed under [MIT-0](LICENSE-OPENAPI): contributions to that file are made under MIT-0. Before your first pull request can be merged, you need to sign the [Contributor License Agreement](CLA.md): once CI starts on the pull request, a comment asks you to post a short sentence that signs it, and the signature covers all your future contributions. The documentation repository, [rualens/docs](https://github.com/rualens/docs), asks for its own signature. Every commit author must sign, so commit with an email linked to your GitHub account.

You keep the copyright in your contributions. The agreement lets the maintainer also distribute them under other licenses, for example in commercial editions of RuaLens, while every contribution stays available under an open source license.
