#!/bin/sh
# Creates the databases and least-privilege roles for RuaLens and Zitadel
# on the first start of the PostgreSQL container.
set -eu

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" \
	-v rualens_pw="$RUALENS_DB_PASSWORD" -v zitadel_pw="$ZITADEL_DB_PASSWORD" <<'EOSQL'
CREATE ROLE rualens LOGIN PASSWORD :'rualens_pw';
CREATE DATABASE rualens OWNER rualens;
CREATE ROLE zitadel LOGIN PASSWORD :'zitadel_pw';
CREATE DATABASE zitadel OWNER zitadel;
EOSQL
