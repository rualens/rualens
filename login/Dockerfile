# syntax=docker/dockerfile:1

# The build clones the API definitions of the pinned Zitadel release, so it needs git and network access. It runs on
# the target platform: the server bundles native modules (sharp).
FROM node:24-alpine AS build
RUN apk add --no-cache git && npm install -g pnpm@12.18.0
WORKDIR /src
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/login/package.json apps/login/
COPY packages/zitadel-client/package.json packages/zitadel-client/
COPY packages/zitadel-proto/package.json packages/zitadel-proto/
RUN --mount=type=cache,target=/root/.local/share/pnpm/store pnpm install --frozen-lockfile
COPY . .
ARG VERSION=dev
ENV NEXT_PUBLIC_RUALENS_VERSION=$VERSION
RUN pnpm generate && pnpm build

FROM node:24-alpine
WORKDIR /app
# The server runs with node alone: npm, npx and corepack, and the packages they bundle, are not needed.
RUN rm -rf /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/corepack \
    /usr/local/bin/npm /usr/local/bin/npx /usr/local/bin/corepack
RUN addgroup --system --gid 1001 nodejs && \
    adduser --system --uid 1001 nextjs
# If /.env-file/.env is mounted into the container, its variables are made available to the server before it starts up.
RUN mkdir -p /.env-file && touch /.env-file/.env && chown -R nextjs:nodejs /.env-file
COPY --from=build --chown=nextjs:nodejs /src/apps/login/.next/standalone ./
COPY LICENSE ZITADEL_VERSION ./
USER nextjs
ENV HOSTNAME="::" \
    PORT="3000" \
    NODE_ENV="production" \
    NODE_OPTIONS="--use-openssl-ca --require /app/load-ssl-cert-dir.cjs" \
    SSL_CERT_FILE="/etc/ssl/certs/ca-certificates.crt" \
    ZITADEL_TLS_ENABLED="false" \
    OTEL_SERVICE_NAME="rualens-login" \
    OTEL_EXPORTER_OTLP_PROTOCOL="http/protobuf"
HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
    CMD ["/usr/local/bin/node", "/app/healthcheck.mjs", "/ui/v2/login/ready"]
ENTRYPOINT ["/app/entrypoint.sh", "node", "apps/login/server.js"]
