#!/bin/sh
# Creates .env from .env.example, replacing every __GENERATE__ placeholder
# with a random secret. Existing .env files are never overwritten.
set -eu
cd "$(dirname "$0")"

if [ -f .env ]; then
	echo ".env already exists; remove it first to generate a new one." >&2
	exit 1
fi
command -v openssl >/dev/null || { echo "openssl is required" >&2; exit 1; }

rand() { openssl rand -base64 48 | tr -dc 'A-Za-z0-9' | cut -c1-"$1"; }

admin_password="$(rand 20)Aa1!"
while IFS= read -r line; do
	case "$line" in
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
echo "  Admin login:    $(grep '^RUALENS_ADMIN_EMAIL=' .env | cut -d= -f2)"
echo "  Admin password: $admin_password"
echo
echo "Review .env (public URLs, admin email), then run: docker compose up -d"
