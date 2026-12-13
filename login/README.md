# RuaLens login

The sign-in, sign-up, password reset, MFA and identity provider pages of RuaLens. It is a fork of the login app of
[Zitadel](https://github.com/zitadel/zitadel) (`apps/login`), restyled like the RuaLens app, and talks to the bundled
Zitadel server, which stays unmodified.

## Layout

| Path | Contents |
|---|---|
| `ZITADEL_VERSION` | The Zitadel release this login is forked from and runs against. The Compose file pins the same server version. |
| `apps/login/` | The Next.js app. RuaLens changes: `src/styles/globals.scss` and `tailwind.config.mjs` (tokens), `src/components/rualens-*.tsx` (frame, logo, brand panel), the restyled components, `src/i18n/request.ts` (texts RuaLens rewrites), `locales/`, and fixes marked with a `RuaLens:` comment, such as the failed password attempts in `src/lib/server/password.ts`. |
| `packages/zitadel-client/`, `packages/zitadel-proto/` | Zitadel's client libraries, unchanged. |
| `scripts/fetch-proto.sh` | Fetches the API definitions (`proto/`, Apache License 2.0) of `ZITADEL_VERSION`; they are not kept here. |
| `Dockerfile` | Builds `ghcr.io/rualens/rualens-login`. |

## Developing

```sh
pnpm install
pnpm generate   # fetches proto/ and builds the client libraries; needs git and network access
pnpm dev        # Next.js on :3000, with apps/login/.env.local (see docs/development.md)
pnpm lint
pnpm test
pnpm build
```

## Updating to a new Zitadel release

1. Copy `apps/login`, `packages/zitadel-client` and `packages/zitadel-proto` of the new release over a scratch
   branch, diff them against the previous release, and port the upstream changes into this directory, keeping the
   RuaLens changes listed above. Leave out what the import left out: acceptance tests, screenshots, `Dockerfile`,
   `Dockerfile.fips`, `project.json`, `vercel.json` and the theme documents.
2. Set `ZITADEL_VERSION` and the `zitadel-api` image in `deploy/compose.yml` to the release.
3. Run `pnpm install`, `pnpm generate`, `pnpm lint`, `pnpm test` and `pnpm build`, then sign in, sign up, reset a
   password and set up MFA against a stack running that release.

## License

This directory is licensed under the [MIT License](LICENSE), like the Zitadel login it comes from, not under the
AGPL-3.0 of the rest of RuaLens. The RuaLens name and logo are not covered by it.
