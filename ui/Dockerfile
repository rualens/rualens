# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:25-alpine AS build
RUN npm install -g pnpm@12.18.0
WORKDIR /src
COPY package.json pnpm-lock.yaml ./
RUN --mount=type=cache,target=/root/.local/share/pnpm/store pnpm install --frozen-lockfile
COPY . .
RUN pnpm build

# Static file server for the single-page app.
FROM caddy:2.11-alpine
# Take Alpine security fixes that are not in the Caddy image yet.
RUN apk upgrade --no-cache
COPY Caddyfile /etc/caddy/Caddyfile
COPY --from=build /src/dist /srv
EXPOSE 8080
