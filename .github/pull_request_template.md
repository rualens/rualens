<!-- Use the issue title as the pull request title, in Conventional Commits format. -->

Closes #

## Summary

<!-- What changes and why, in a few lines. -->

## Checklist

- [ ] Tests cover the change, and the checks of each changed part pass: `make lint test` in `core/`, `pnpm lint && pnpm build` in `ui/`, `pnpm lint && pnpm test && pnpm build` in `login/`.
- [ ] User-visible changes have a line under `## [Unreleased]` in `CHANGELOG.md`.
- [ ] Changes to an API route, its body or its response are reflected in `core/internal/api/openapi.yaml`.
- [ ] I have signed the [Contributor License Agreement](https://github.com/rualens/rualens/blob/main/CLA.md), or will when asked.
