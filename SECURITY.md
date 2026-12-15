# Security policy

## Reporting a vulnerability

Please do not open public issues for security problems. Report them privately with
[Report a vulnerability](https://github.com/rualens/rualens/security/advisories/new) on the repository's Security tab.

Include the affected version, steps to reproduce and the impact you expect. You will receive an acknowledgement
within a few days. Please give us reasonable time to release a fix before any public disclosure.

## Scope

- The code in this repository and the images published from it: `ghcr.io/rualens/rualens-core`,
  `ghcr.io/rualens/rualens-ui` and `ghcr.io/rualens/rualens-login`.
- The sign-in pages served by the login image, a fork of Zitadel's login in `login/`. A problem that also affects
  Zitadel's own login is welcome here too; we report it upstream.
- The Docker Compose stack in `deploy/` and its default configuration.
- The documentation site (https://docs.rualens.app) and the public demo (https://demo.rualens.app).

Vulnerabilities in the components the stack bundles, such as Zitadel, PostgreSQL, Valkey or Caddy, belong to their
projects. Report them here only when the way RuaLens configures or uses them makes the problem exploitable.

## Supported versions

Until v1.0, only the latest release receives security fixes. They ship in the next release, a patch or a minor one,
listed under **Security** in the [changelog](CHANGELOG.md) and in the release notes. Instances show the security
fixes of the releases they are missing to their administrators, and can email them.

## Severity

Each security fix in the changelog starts with its severity, taken from its advisory when there is one:

| Severity | CVSS score | Meaning |
|---|---|---|
| **Critical** | 9.0–10.0 | Exploitable without an account or user interaction, with a severe impact, such as running code or reading every organization's data. |
| **High** | 7.0–8.9 | A severe impact that needs an account, a specific configuration or a user's action. |
| **Medium** | 4.0–6.9 | A limited impact, or one that needs privileges or unlikely conditions. |
| **Low** | 0.1–3.9 | A minor impact, or hardening against a problem not shown to be exploitable. |

A reported vulnerability is scored with CVSS in its GitHub security advisory, for the Compose stack with its default
configuration. A release has the highest severity of its fixes; a fix without a severity, such as an updated
dependency, is shown as **Security**.

## Verifying the images

From v0.11.0, the release workflow signs every published image, for each architecture, with
[cosign](https://docs.sigstore.dev/cosign/) keyless signing, and attaches a build provenance attestation. To check
that an image was built by the release workflow of this repository, with cosign 3 or later (the signatures are
stored in the Sigstore bundle format, which cosign 2 does not find):

```sh
cosign verify ghcr.io/rualens/rualens-core:0.11.0 \
  --certificate-identity-regexp '^https://github\.com/rualens/rualens/\.github/workflows/release\.yml@' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The same command works for `rualens-ui` and `rualens-login`, by tag or by digest. The certificate of a tag's release
names `refs/tags/vX.Y.Z`; an older tag published by hand names the branch the workflow ran from. To read the
provenance, which names the workflow, its commit and the tag:

```sh
docker buildx imagetools inspect ghcr.io/rualens/rualens-core:0.11.0 --format '{{ json .Provenance }}'
```

## Verifying the deploy bundle and the install script

From v0.12.0, each GitHub Release also has `rualens-deploy-X.Y.Z.tar.gz`, the files of the `deploy` folder at the
tag with a `MANIFEST` of their SHA-256 checksums, and `install.sh`. The release workflow signs both with cosign
keyless signing and attaches their Sigstore bundles, `rualens-deploy-X.Y.Z.tar.gz.sigstore.json` and
`install.sh.sigstore.json`. To check them, with cosign 3 or later:

```sh
for f in rualens-deploy-0.12.0.tar.gz install.sh; do
  cosign verify-blob "$f" --bundle "$f.sigstore.json" \
    --certificate-identity https://github.com/rualens/rualens/.github/workflows/release.yml@refs/tags/v0.12.0 \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com
done
```

Then check the files of the bundle against its manifest:

```sh
mkdir rualens && tar -xzf rualens-deploy-0.12.0.tar.gz -C rualens
(cd rualens && sha256sum -c --strict MANIFEST)
```

On macOS, use `shasum -a 256 -c` instead of `sha256sum -c --strict`.
