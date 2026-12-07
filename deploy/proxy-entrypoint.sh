#!/bin/sh
# Entrypoint of the proxy service: sets the Caddyfile's site addresses from
# the public URLs, then starts Caddy, or runs the command given instead (CI
# uses it to validate the Caddyfile).
#
# With PROXY_TLS=external another proxy in front terminates TLS and forwards
# plain HTTP to port 8080: both sites are then served over HTTP on that port,
# whatever the scheme of the public URLs, and the X-Forwarded-* headers of
# PROXY_TRUSTED_PROXIES (private networks by default) are trusted.
set -eu

# site prints the site address of a public URL.
site() {
	if [ "${PROXY_TLS:-auto}" = external ] && [ -n "$1" ]; then
		host=${1#*://}
		host=${host%%/*}
		host=${host%:*}
		echo "http://$host"
	else
		echo "$1"
	fi
}

RUALENS_SITE=$(site "${RUALENS_PUBLIC_URL:-}")
AUTH_SITE=$(site "${AUTH_PUBLIC_URL:-}")
if [ "${PROXY_TLS:-auto}" = external ]; then
	PROXY_TRUSTED_PROXIES=${PROXY_TRUSTED_PROXIES:-private_ranges}
else
	PROXY_TRUSTED_PROXIES=
fi
export RUALENS_SITE AUTH_SITE PROXY_TRUSTED_PROXIES

if [ $# -eq 0 ]; then
	set -- caddy run --config /etc/caddy/Caddyfile --adapter caddyfile
fi
exec "$@"
