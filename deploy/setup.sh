#!/bin/sh
# Creates .env from .env.example, replacing every __GENERATE__ placeholder
# with a random secret. Existing .env files are never overwritten.
#
# Usage: ./setup.sh [--external-idp]
#
# Users sign in through the bundled Zitadel unless --external-idp is given or
# chosen at the prompt; the RUALENS_OIDC_* variables must then be filled in.
set -eu
cd "$(dirname "$0")"

if [ -f .env ]; then
	echo ".env already exists; remove it first to generate a new one." >&2
	exit 1
fi
command -v openssl >/dev/null || { echo "openssl is required" >&2; exit 1; }

external=false
case "${1:-}" in
--external-idp) external=true ;;
"")
	if [ -t 0 ]; then
		printf 'Sign in with the bundled Zitadel? Answer n to use an external OIDC provider such as Entra ID or Keycloak. [Y/n] '
		read -r answer
		case "$answer" in [nN]*) external=true ;; esac
	fi
	;;
*)
	echo "usage: $0 [--external-idp]" >&2
	exit 2
	;;
esac

rand() { openssl rand -base64 48 | tr -dc 'A-Za-z0-9' | cut -c1-"$1"; }

admin_password="$(rand 20)Aa1!"
while IFS= read -r line; do
	case "$line" in
	"# COMPOSE_FILE="*) if $external; then echo "${line#\# }"; else echo "$line"; fi ;;
	RUALENS_ENCRYPTION_KEY=__GENERATE__) echo "RUALENS_ENCRYPTION_KEY=$(openssl rand -base64 32)" ;;
	ZITADEL_MASTERKEY=__GENERATE__) echo "ZITADEL_MASTERKEY=$(rand 32)" ;;
	RUALENS_ADMIN_PASSWORD=__GENERATE__) echo "RUALENS_ADMIN_PASSWORD=$admin_password" ;;
	*=__GENERATE__) echo "${line%%=*}=$(rand 40)" ;;
	*) echo "$line" ;;
	esac
done < .env.example > .env
chmod 600 .env

echo "Created .env"
echo
if $external; then
	echo "  Sign-in: external OIDC provider."
	echo "  Set RUALENS_OIDC_ISSUER and RUALENS_OIDC_CLIENT_ID in .env (see https://docs.rualens.app/install/sign-in/),"
	echo "  then run: docker compose up -d"
else
	echo "  Admin login:    $(grep '^RUALENS_ADMIN_EMAIL=' .env | cut -d= -f2)"
	echo "  Admin password: $admin_password"
	echo
	echo "Review .env (public URLs, admin email), then run: docker compose up -d"
fi
