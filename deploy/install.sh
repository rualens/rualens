#!/bin/sh
# Installs RuaLens with Docker Compose, without cloning the repository.
#
#   curl -fsSLO https://github.com/rualens/rualens/releases/latest/download/install.sh
#   sh install.sh
#
# It downloads the deploy bundle of a release, verifies its signature, asks a
# few questions (or reads them from options), writes .env with random secrets,
# verifies the images and starts the stack. Run it with --help for the options,
# and see https://docs.rualens.app/install/.
set -eu

REPO=rualens/rualens
RELEASES_URL=https://www.rualens.app/releases/v1.json
COSIGN_IMAGE=ghcr.io/sigstore/cosign/cosign:v3.0.2
CERT_ISSUER=https://token.actions.githubusercontent.com
MIN_COMPOSE=2.24.4
DOCS=https://docs.rualens.app

usage() {
	cat <<'EOF'
Usage: install.sh [options]
       install.sh --check [--files | --stack] [--target X.Y.Z] [--no-verify] [--dir DIR]

Installs RuaLens with Docker Compose. Without options it asks what it needs;
without a terminal it reads everything from the options below.

Checking an installation (changes nothing; exits with 1 when a check fails):
  --check               Check the installation in DIR (default: the folder of
                        this script, or the current one): its version, its
                        files and settings against those of its release, the
                        Compose files and the signatures of its images, then
                        the running stack: containers, addresses and
                        certificates, sign-in, database, queue and disk
  --files               With --check: only the files, settings and images
  --stack               With --check: only the running stack
  --target X.Y.Z        Also show what upgrading to X.Y.Z would change

Backups (run in the installation folder, or give it with --dir):
  --backup DIR          Write one archive to DIR with both databases, the
                        files of the installation folder with .env, and the
                        volumes of the certificates and the Zitadel tokens
  --keep N              With --backup: remove the oldest backups in DIR
                        beyond N
  --restore FILE        Restore a backup in the installation folder, which
                        must run the same version, or in an empty folder
                        (default: ./rualens), e.g. on a new server; asks for
                        confirmation unless --yes

Installation:
  --dir DIR             Installation folder (default: ./rualens)
  --version X.Y.Z       Release to install (default: the latest stable release)
  --bundle FILE         Use a downloaded deploy bundle instead of downloading it;
                        its signature is read from FILE.sigstore.json
  --no-verify           Do not verify the signatures of the bundle and the images
  --no-start            Write the files without starting the stack
  --yes                 Accept the defaults without asking

Addresses and certificates:
  --local               Try RuaLens on this computer (http://localhost)
  --url URL             App URL, e.g. https://dmarc.example.com
  --auth-url URL        Sign-in URL (default: auth. and the app's domain)
  --tls MODE            auto (Let's Encrypt, default), custom, external (a proxy
                        in front terminates TLS) or internal (local authority)
  --cert FILE           Certificate chain covering both names (--tls custom)
  --key FILE            Its private key (--tls custom)
  --http-port PORT      Plain HTTP port of a server (default: 80; 8080 with
                        --tls external)

Sign-in:
  --admin-email EMAIL   Administrator's email (with --external-idp, the email of
                        your account at the provider)
  --admin-password PWD  Administrator's password, at least 12 characters with
                        upper and lower case letters, a digit and a symbol
                        (default: generated)
  --external-idp        Sign in with an external OIDC provider instead of the
                        bundled Zitadel
  --oidc-issuer URL     Issuer of the external provider
  --oidc-client-id ID   Client ID of the RuaLens web app at the provider
  --oidc-audiences LIST Extra accepted audiences, comma-separated

  -h, --help            Show this help
EOF
}

# --- Output ------------------------------------------------------------------

color=no
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ] && [ "${TERM:-dumb}" != dumb ]; then
	color=yes
fi
esc=$(printf '\033')
paint() { # code text
	if [ "$color" = yes ]; then printf '%s[%sm%s%s[0m' "$esc" "$1" "$2" "$esc"; else printf '%s' "$2"; fi
}
say() { printf '%s\n' "$*"; }
step() { printf '\n%s\n' "$(paint 1 "$*")"; }
ok() { printf '  %s %s\n' "$(paint 32 '✓')" "$*"; }
warn() { printf '  %s %s\n' "$(paint 33 '!')" "$*" >&2; warnings=$((warnings + 1)); }
die() {
	printf '%s %s\n' "$(paint 31 'Error:')" "$*" >&2
	exit 1
}
warnings=0

brand() {
	if [ "$color" != yes ]; then
		printf '%s' "$1"
	elif [ "$(tput colors 2>/dev/null || echo 8)" -ge 256 ]; then
		paint '38;5;35' "$1"
	else
		paint 32 "$1"
	fi
}

banner() {
	say
	say "$(brand "      .-''''-.         ")"
	say "$(brand "    .'  .--.  '.       ")"
	say "$(brand "   /   / () \\   \\      ")$(paint 1 RuaLens)"
	say "$(brand "   \\   \\    /   /      ")Self-hosted DMARC report analyzer"
	say "$(brand "    '.  '--'  .'       ")installing v$1"
	say "$(brand "      '-....-'         ")"
}

# --- Questions -----------------------------------------------------------------

interactive=no

# ask VAR "Question" [default]: sets VAR, unless an option already did.
ask() {
	eval "cur=\${$1:-}"
	[ -n "$cur" ] && return 0
	if [ "$interactive" = yes ]; then
		if [ -n "${3:-}" ]; then
			printf '%s [%s]: ' "$2" "$3" >/dev/tty
		else
			printf '%s: ' "$2" >/dev/tty
		fi
		IFS= read -r answer </dev/tty || answer=
		[ -n "$answer" ] || answer=${3:-}
		eval "$1=\$answer"
	else
		eval "$1=\${3:-}"
	fi
}

# ask_yn VAR "Question" yes|no
ask_yn() {
	eval "cur=\${$1:-}"
	[ -n "$cur" ] && return 0
	if [ "$interactive" = yes ]; then
		if [ "$3" = yes ]; then hint=Y/n; else hint=y/N; fi
		printf '%s [%s] ' "$2" "$hint" >/dev/tty
		IFS= read -r answer </dev/tty || answer=
		case "$answer" in
		[yY]*) eval "$1=yes" ;;
		[nN]*) eval "$1=no" ;;
		*) eval "$1=\$3" ;;
		esac
	else
		eval "$1=\$3"
	fi
}

# --- Helpers -----------------------------------------------------------------

# version_ge A B: whether version A is B or later.
version_ge() {
	a=$1 b=$2
	while [ -n "$a$b" ]; do
		x=${a%%.*} y=${b%%.*}
		x=${x:-0} y=${y:-0}
		[ "$x" -gt "$y" ] 2>/dev/null && return 0
		[ "$x" -lt "$y" ] 2>/dev/null && return 1
		case "$a" in *.*) a=${a#*.} ;; *) a= ;; esac
		case "$b" in *.*) b=${b#*.} ;; *) b= ;; esac
	done
	return 0
}

rand() { openssl rand -base64 48 | tr -dc 'A-Za-z0-9' | cut -c1-"$1"; }

# url_host URL: the host of URL, without scheme, port or path.
url_host() {
	h=${1#*://}
	h=${h%%/*}
	case "$h" in
	\[*) h=${h%%]*}] ;;
	*) h=${h%%:*} ;;
	esac
	printf '%s' "$h"
}

# url_port URL: the port of URL, or the default of its scheme.
url_port() {
	h=${1#*://}
	h=${h%%/*}
	case "$h" in
	*\]:*) printf '%s' "${h##*]:}" ;;
	\[*) default_port "$1" ;;
	*:*) printf '%s' "${h##*:}" ;;
	*) default_port "$1" ;;
	esac
}
default_port() { case "$1" in https://*) echo 443 ;; *) echo 80 ;; esac; }

# normalize_url URL: adds https:// to a bare host name and drops a final slash.
normalize_url() {
	u=$1
	case "$u" in
	http://* | https://*) ;;
	*) u="https://$u" ;;
	esac
	u=${u%/}
	printf '%s' "$u"
}

valid_port() { case "$1" in '' | *[!0-9]*) return 1 ;; esac; [ "$1" -ge 1 ] && [ "$1" -le 65535 ]; }

# port_in_use PORT: whether a program listens on PORT; false when it cannot tell.
port_in_use() {
	if command -v ss >/dev/null 2>&1; then
		ss -Htln "sport = :$1" 2>/dev/null | grep -q .
	elif command -v lsof >/dev/null 2>&1; then
		lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1
	elif command -v netstat >/dev/null 2>&1; then
		netstat -an 2>/dev/null | grep -i listen | grep -Eq "[.:]$1[[:space:]]"
	else
		return 1
	fi
}

# resolve NAME: the addresses NAME resolves to, one per line.
resolve() {
	if command -v getent >/dev/null 2>&1; then
		getent ahosts "$1" 2>/dev/null | awk '{ print $1 }' | sort -u
	elif command -v dscacheutil >/dev/null 2>&1; then
		dscacheutil -q host -a name "$1" 2>/dev/null | awk '/address:/ { print $2 }' | sort -u
	fi
}

# local_addresses: the addresses of this machine's interfaces, one per line.
local_addresses() {
	if command -v ip >/dev/null 2>&1; then
		ip -o addr show 2>/dev/null | awk '{ sub(/\/.*/, "", $4); print $4 }'
	elif command -v ifconfig >/dev/null 2>&1; then
		ifconfig 2>/dev/null | awk '$1 == "inet" || $1 == "inet6" { sub(/%.*/, "", $2); print $2 }'
	fi
}

check_dns() {
	addrs=$(resolve "$1")
	if [ -z "$addrs" ]; then
		warn "$1 does not resolve yet: point it to this server before starting."
		return 0
	fi
	mine=$(local_addresses)
	for a in $addrs; do
		if printf '%s\n' "$mine" | grep -qxF "$a"; then
			ok "$1 points to this server ($a)."
			return 0
		fi
	done
	warn "$1 resolves to $(printf '%s' "$addrs" | tr '\n' ' ')which is not an address of this server; ignore this if a router or load balancer forwards it here."
}

# cert_covers CERT NAME: whether a DNS name of CERT, wildcards included,
# covers NAME.
cert_covers() {
	n=$(printf '%s' "$2" | tr '[:upper:]' '[:lower:]')
	openssl x509 -in "$1" -noout -text 2>/dev/null |
		awk '/Subject Alternative Name/ { getline; print }' | tr ',' '\n' |
		sed -n 's/^[[:space:]]*DNS:\([^[:space:]]*\).*/\1/p' | tr '[:upper:]' '[:lower:]' | (
		while IFS= read -r c; do
			[ "$c" = "$n" ] && exit 0
			case "$c" in
			"*."*) [ "${n#*.}" = "${c#??}" ] && exit 0 ;;
			esac
		done
		exit 1
	)
}

abspath() { # FILE: its absolute path, when it exists
	if [ -f "$1" ]; then
		printf '%s/%s' "$(cd "$(dirname "$1")" && pwd)" "$(basename "$1")"
	else
		printf '%s' "$1"
	fi
}

sha256_check() { # in the current folder
	if command -v sha256sum >/dev/null 2>&1; then
		out=$(sha256sum -c --strict MANIFEST 2>&1) || { printf '%s\n' "$out" | grep -v ': OK$' >&2; return 1; }
	else
		out=$(shasum -a 256 -c MANIFEST 2>&1) || { printf '%s\n' "$out" | grep -v ': OK$' >&2; return 1; }
	fi
}

# cosign ARGS: runs cosign 3, or its image when cosign 3 is not installed. The
# current folder is mounted at /work for the files to verify.
cosign_run() {
	if command -v cosign >/dev/null 2>&1 &&
		[ "$(cosign version 2>/dev/null | sed -n 's/^GitVersion:[[:space:]]*v\{0,1\}\([0-9]*\).*/\1/p')" -ge 3 ] 2>/dev/null; then
		cosign "$@"
	else
		docker run --rm -v "$PWD:/work:ro" -w /work "$COSIGN_IMAGE" "$@"
	fi
}

identity() { printf 'https://github.com/%s/.github/workflows/release.yml@refs/tags/v%s' "$REPO" "${1:-$version}"; }

verify_blob() { # FILE [VERSION], in the current folder
	cosign_run verify-blob "$1" --bundle "$1.sigstore.json" \
		--certificate-identity "$(identity "${2:-}")" --certificate-oidc-issuer "$CERT_ISSUER" >/dev/null 2>&1
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi
}

# env_quote VALUE: VALUE as .env needs it.
env_quote() {
	case "$1" in
	*[!A-Za-z0-9._:/@+,=-]*) printf "'%s'" "$1" ;;
	*) printf '%s' "$1" ;;
	esac
}

latest_version() {
	curl -fsSL "$RELEASES_URL" | grep -o '"version"[[:space:]]*:[[:space:]]*"v[0-9]*\.[0-9]*\.[0-9]*"' |
		head -n 1 | sed 's/.*"v\([0-9.]*\)"/\1/'
}

compose() { docker compose "$@"; }

# --- Options -------------------------------------------------------------------

dir='' version='' bundle='' no_verify='' no_start='' yes=''
mode='' app_url='' auth_url='' tls='' cert='' key='' http_port=''
admin_email='' admin_password='' external_idp='' oidc_issuer='' oidc_client_id='' oidc_audiences=''
try='' bundled='' verify='' start='' go=''
dir_set=no
version_set=no
action=install
target=''
scope=all
backup_dir='' keep='' restore_file=''

need() {
	if [ $# -lt 2 ] || [ -z "$2" ]; then
		echo "$1 needs a value; see --help" >&2
		exit 2
	fi
}

while [ $# -gt 0 ]; do
	opt=$1
	case "$opt" in
	--*=*)
		val=${opt#*=}
		opt=${opt%%=*}
		shift
		set -- "$opt" "$val" "$@"
		continue
		;;
	esac
	case "$opt" in
	-h | --help) usage; exit 0 ;;
	--dir) need "$@"; dir=$2; dir_set=yes; shift ;;
	--version) need "$@"; version=${2#v}; version_set=yes; shift ;;
	--bundle) need "$@"; bundle=$2; shift ;;
	--no-verify) no_verify=yes ;;
	--check) action=check ;;
	--files) scope=files ;;
	--stack) scope=stack ;;
	--backup) need "$@"; action=backup; backup_dir=$2; shift ;;
	--keep) need "$@"; keep=$2; shift ;;
	--restore) need "$@"; action=restore; restore_file=$2; shift ;;
	--target) need "$@"; target=${2#v}; shift ;;
	--no-start) no_start=yes ;;
	--yes) yes=yes ;;
	--local) mode=local ;;
	--url) need "$@"; app_url=$2; shift ;;
	--auth-url) need "$@"; auth_url=$2; shift ;;
	--tls) need "$@"; tls=$2; shift ;;
	--cert) need "$@"; cert=$2; shift ;;
	--key) need "$@"; key=$2; shift ;;
	--http-port) need "$@"; http_port=$2; shift ;;
	--admin-email) need "$@"; admin_email=$2; shift ;;
	--admin-password) need "$@"; admin_password=$2; shift ;;
	--external-idp) external_idp=yes ;;
	--oidc-issuer) need "$@"; oidc_issuer=$2; external_idp=yes; shift ;;
	--oidc-client-id) need "$@"; oidc_client_id=$2; external_idp=yes; shift ;;
	--oidc-audiences) need "$@"; oidc_audiences=$2; external_idp=yes; shift ;;
	*) echo "unknown option $opt; see --help" >&2; exit 2 ;;
	esac
	shift
done

[ -n "$app_url" ] && [ -z "$mode" ] && mode=server
case "$tls" in '' | auto | custom | external | internal) ;; *) echo "--tls is auto, custom, external or internal" >&2; exit 2 ;; esac
[ -n "$cert$key" ] && [ -z "$tls" ] && tls=custom
[ -z "$http_port" ] || valid_port "$http_port" || { echo "--http-port is a port number" >&2; exit 2; }
if [ -n "$version" ] && ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
	echo "--version is a release such as 0.12.0" >&2
	exit 2
fi

# --- Check -----------------------------------------------------------------------

problems=0
problem() { # TEXT [WHAT TO DO]
	printf '  %s %s\n' "$(paint 31 '✗')" "$1"
	[ -z "${2:-}" ] || printf '    %s\n' "$2"
	problems=$((problems + 1))
}

env_get() { # KEY: its value in .env, without quotes
	v=$(sed -n "s/^$1=//p" .env | tail -n 1)
	case "$v" in
	\'*\') v=${v#\'} v=${v%\'} ;;
	\"*\") v=${v#\"} v=${v%\"} ;;
	esac
	printf '%s' "$v"
}

env_keys() { sed -n 's/^\([A-Za-z_][A-Za-z0-9_]*\)=.*/\1/p' "$1" | sort -u; }

is_release() { printf '%s' "$1" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; }

make_manifest() { # in the current folder
	mf=$(mktemp)
	find . -type f ! -name MANIFEST | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r f; do
		sha256 "$f"
	done >"$mf"
	mv "$mf" MANIFEST
	chmod 644 MANIFEST
}

# fetch_release VERSION DEST: the deploy files of VERSION in DEST, from its
# signed bundle, or from its tag for releases before the first bundle. Fails
# with 2 when a bundle does not verify.
fetch_release() {
	fv=$1 dest=$2
	mkdir -p "$dest"
	name=rualens-deploy-$fv.tar.gz
	base=https://github.com/$REPO/releases/download/v$fv
	if curl -fsSL -o "$work/$name" "$base/$name" 2>/dev/null; then
		if [ "$no_verify" != yes ]; then
			curl -fsSL -o "$work/$name.sigstore.json" "$base/$name.sigstore.json" 2>/dev/null || return 2
			(cd "$work" && verify_blob "$name" "$fv") || return 2
		fi
		tar -xzf "$work/$name" -C "$dest"
		return
	fi
	paths=$(curl -fsSL "https://api.github.com/repos/$REPO/git/trees/v$fv?recursive=1" 2>/dev/null |
		grep -o '"path": *"deploy/[^"]*"' | sed 's/.*"deploy\/\([^"]*\)"$/\1/') || return 1
	[ -n "$paths" ] || return 1
	for f in $paths; do
		mkdir -p "$dest/$(dirname "$f")"
		# Folders of the tree do not download.
		curl -fsSL -o "$dest/$f" "https://raw.githubusercontent.com/$REPO/v$fv/deploy/$f" 2>/dev/null || rm -f "${dest:?}/${f:?}"
	done
	(cd "$dest" && make_manifest)
}

# hardening ARGS: the settings that keep the RuaLens services confined, as
# docker compose ARGS config gives them, one per line.
hardening() {
	compose "$@" config 2>/dev/null | awk '
		/^services:/ { s = 1; next }
		/^[^ ]/ { s = 0 }
		s && /^  [^ ]/ { svc = $1; sub(/:$/, "", svc); key = ""; next }
		svc !~ /^(api|worker|scheduler|bootstrap|ui|zitadel-login)$/ { next }
		s && /^    [^ ]/ {
			key = $1; sub(/:.*/, "", key)
			if (key ~ /^(image|read_only|cap_drop|cap_add|security_opt|tmpfs|privileged|pid|ipc|network_mode)$/) {
				v = $0; sub(/^    [^:]*:[ ]*/, "", v); print svc ": " key " " v
			} else key = ""
			next
		}
		s && key != "" && /^      - / { v = $0; sub(/^      - /, "", v); print svc ": " key " " v }
	' | sort
}

check_version() {
	step "Version"
	version=$(env_get RUALENS_VERSION)
	running=$(compose exec -T api /usr/local/bin/rualens version 2>/dev/null | tr -d '\r' || true)
	ref=$version
	if ! is_release "$version"; then
		ref=$running
		problem "RUALENS_VERSION is ${version:-empty}, not a release." \
			"Set it to the release you run${running:+, $running}, so that a restart never pulls another release."
	fi
	if [ -z "$running" ]; then
		say "  - The API is not running: the version it runs is not checked."
	elif [ "$running" != "$version" ] && is_release "$version"; then
		problem "The API runs $running, but .env sets $version." "Run docker compose up -d to run the images of $version."
	else
		ok "RuaLens $running"
	fi
	if ! is_release "$ref" && [ -f VERSION ]; then
		ref=$(cat VERSION)
	fi
	is_release "$ref" || die "the version of this installation is unknown: set RUALENS_VERSION in .env."
}

check_files() {
	step "Files"
	rel=$work/release
	got=0
	fetch_release "$ref" "$rel" || got=$?
	if [ "$got" -eq 2 ]; then
		problem "The deploy bundle of $ref does not verify." "Check the network, or run the check with --no-verify."
		return 1
	elif [ "$got" -ne 0 ]; then
		if [ -f MANIFEST ] && [ "$(cat VERSION 2>/dev/null)" = "$ref" ]; then
			warn "Could not download the files of $ref: comparing with the local MANIFEST."
			mkdir -p "$rel"
			# The files compared with the manifest stand for the release's.
			cp MANIFEST "$rel/MANIFEST"
			for f in .env.example compose*.yml; do
				[ ! -f "$f" ] || cp "$f" "$rel/"
			done
		else
			problem "Could not download the files of $ref." "Check the network, or run the check again later."
			return 1
		fi
	fi
	before=$problems
	while read -r h f; do
		[ "$f" = VERSION ] && continue
		if [ ! -f "$f" ]; then
			problem "$f is missing." "Restore it from the deploy bundle of $ref."
		elif [ "$(sha256 "$f" | cut -d' ' -f1)" != "$h" ]; then
			problem "$f differs from release $ref." \
				"Move your changes to compose.override.yml, and restore the file from the deploy bundle of $ref."
		fi
	done <"$rel/MANIFEST"
	[ "$problems" -ne "$before" ] || ok "Every file of release $ref is unchanged."

	[ -f "$rel/.env.example" ] || return 0
	step "Settings"
	before=$problems
	for k in $(env_keys "$rel/.env.example"); do
		grep -q "^$k=" .env ||
			problem "$k is missing from .env." "Add it from .env.example of $ref: $(grep "^$k=" "$rel/.env.example" | head -n 1)"
	done
	known=$(
		{
			sed -n 's/^#[[:space:]]*\([A-Z_][A-Z0-9_]*\)=.*/\1/p' "$rel/.env.example"
			env_keys "$rel/.env.example"
			# shellcheck disable=SC2016 # a literal ${
			cat "$rel"/compose*.yml 2>/dev/null | grep -o '\${[A-Z_][A-Z0-9_]*' | cut -c3-
		} | sort -u
	)
	for k in $(env_keys .env); do
		case "$k" in COMPOSE_*) continue ;; esac
		printf '%s\n' "$known" | grep -qx "$k" ||
			problem "$k in .env is not read by release $ref." "Remove it, or check its name in .env.example."
	done
	[ "$problems" -ne "$before" ] || ok "Every setting of release $ref is in .env."
}

check_compose() {
	step "Compose"
	cv=$(docker compose version --short 2>/dev/null || echo 0)
	cv=${cv#v}
	cv=${cv%%[-+]*}
	if version_ge "$cv" "$MIN_COMPOSE"; then
		ok "Compose $cv"
	else
		problem "Compose is $cv." "Update Docker Compose to $MIN_COMPOSE or later."
	fi
	base=''
	files=$(env_get COMPOSE_FILE)
	for f in $(printf '%s' "${files:-compose.yml}" | tr ':' ' '); do
		case "$f" in compose.yml | compose.external-idp.yml) base="$base -f $f" ;; esac
	done
	# shellcheck disable=SC2086 # base is a list of options
	hardening $base >"$work/base"
	hardening >"$work/effective"
	if cmp -s "$work/base" "$work/effective"; then
		ok "The Compose files keep the images and the confinement of the RuaLens services."
		return 0
	fi
	comm -3 "$work/base" "$work/effective" | sed 's/^[[:space:]]*//' >"$work/diff"
	sed 's/:.*//' "$work/diff" | sort -u >"$work/services"
	while IFS= read -r svc; do
		keys=$(grep "^$svc: " "$work/diff" | awk '{ print $2 }' | sort -u | tr '\n' ' ')
		problem "Your Compose files change ${keys% } of the $svc service." \
			"Keep its image, read-only file system, capabilities and tmpfs mounts: see $DOCS/upgrade/versions/v0-11/."
	done <"$work/services"
}

check_images() {
	step "Images"
	if [ "$no_verify" = yes ]; then
		say "  - Not verified (--no-verify)."
		return 0
	fi
	# The image each container runs, by name and ID, or those Compose would run.
	refs=$(compose ps -q 2>/dev/null | xargs docker inspect --format '{{.Config.Image}} {{.Image}}' 2>/dev/null || true)
	[ -n "$refs" ] || refs=$(compose config --images | awk '{ print $1, $1 }')
	printf '%s\n' "$refs" | grep "^ghcr.io/$REPO-" | sort -u >"$work/images"
	while read -r img id; do
		d=$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$id" 2>/dev/null |
			grep "^${img%:*}@" | head -n 1 || true)
		if [ -z "$d" ]; then
			problem "$img was built or loaded on this machine: it has no published digest." \
				"Run docker compose pull and docker compose up -d to run the published images of $ref."
		elif cosign_run verify "$d" --certificate-identity "$(identity "$ref")" --certificate-oidc-issuer "$CERT_ISSUER" >/dev/null 2>&1; then
			ok "${img%:*} is signed by the release workflow of v$ref."
		else
			problem "$img (${d#*@}) is not signed by the release workflow of v$ref." \
				"Run docker compose pull and docker compose up -d to run the published images of $ref."
		fi
	done <"$work/images"
}

check_target() {
	step "Upgrading to $target"
	is_release "$target" || die "--target is a release such as 0.12.0."
	if [ "$target" = "$ref" ] || ! version_ge "$target" "$ref"; then
		die "--target must be later than $ref."
	fi
	trel=$work/target
	fetch_release "$target" "$trel" || die "could not get the files of $target."
	added=0
	for k in $(env_keys "$trel/.env.example"); do
		grep -q "^$k=" .env && continue
		[ "$added" -gt 0 ] || say "  New settings, to add to .env:"
		say "    $(grep "^$k=" "$trel/.env.example" | head -n 1)"
		added=$((added + 1))
	done
	[ "$added" -gt 0 ] || say "  No new settings."
	if [ -f "$rel/MANIFEST" ]; then
		changes=$(
			{
				awk '{ print $2, $1 }' "$rel/MANIFEST"
				awk '{ print "+" $2, $1 }' "$trel/MANIFEST"
			} | awk '
				/^\+/ { f = substr($1, 2); t[f] = $2; next }
				{ o[$1] = $2 }
				END {
					for (f in t) if (!(f in o)) print "added:   " f; else if (o[f] != t[f]) print "changed: " f
					for (f in o) if (!(f in t)) print "removed: " f
				}' | grep -v ' VERSION$' | sort
		)
		if [ -n "$changes" ]; then
			say "  Files of the deploy folder:"
			printf '%s\n' "$changes" | sed 's/^/    /'
		fi
	fi
	say "  Read before upgrading:"
	major=${ref%%.*}
	m=${ref#*.}
	m=${m%%.*}
	tmajor=${target%%.*}
	tm=${target#*.}
	tm=${tm%%.*}
	if [ "$major" = "$tmajor" ]; then
		while [ "$m" -lt "$tm" ]; do
			m=$((m + 1))
			page=$DOCS/upgrade/versions/v$major-$m/
			if curl -fsI "$page" >/dev/null 2>&1; then say "    $page"; fi
		done
	fi
	say "    $DOCS/upgrade/"
	say "  Nothing was changed."
}

# --- Checks of the running stack ---------------------------------------------------

# url_hostport URL: the host of URL with its port when it is not the default.
url_hostport() {
	hp=${1#*://}
	printf '%s' "${hp%%/*}"
}

check_containers() {
	step "Containers"
	before=$problems
	for svc in $(compose config --services); do
		IFS='|' read -r st health code <<EOF
$(compose ps -a --format '{{.State}}|{{.Health}}|{{.ExitCode}}' "$svc" 2>/dev/null | head -n 1)
EOF
		if [ "$svc" = bootstrap ]; then
			if [ "$st" != exited ] || [ "$code" != 0 ]; then
				problem "bootstrap has not completed (${st:-not created}${code:+, exit code $code})." \
					"See docker compose logs bootstrap."
			fi
		elif [ "$st" != running ]; then
			problem "$svc is ${st:-not created}." "Start it with docker compose up -d, and see docker compose logs $svc."
		elif [ -n "$health" ] && [ "$health" != healthy ]; then
			problem "$svc is $health." "See docker compose logs $svc."
		fi
	done
	if [ "$problems" -eq "$before" ]; then
		if compose config --services | grep -qx bootstrap; then
			ok "Every service is running, and bootstrap has completed."
		else
			ok "Every service is running."
		fi
	fi
}

check_addresses() {
	step "Addresses and certificates"
	tls=$(env_get PROXY_TLS)
	# Caddy's local authority issues certificates for 12 hours and renews them
	# with 4 hours left; other certificates should have 14 days left.
	if [ "$tls" = internal ]; then
		margin=7200 margin_text="2 hours"
	else
		margin=1209600 margin_text="14 days"
	fi
	urls=$(env_get RUALENS_PUBLIC_URL)
	if compose config --services | grep -qx zitadel-api; then urls="$urls $(env_get AUTH_PUBLIC_URL)"; fi
	for u in $urls; do
		h=$(url_host "$u")
		case "$h" in
		localhost | *.localhost | 127.* | ::1) ;;
		*) [ "$tls" = external ] || check_dns "$h" ;;
		esac
		if curl -sSk -o /dev/null --max-time 15 "$u/" 2>/dev/null; then
			ok "$u answers."
		else
			problem "$u does not answer." "Check the proxy service (docker compose logs proxy), the firewall and the DNS."
			continue
		fi
		case "$u" in https://*) ;; *) continue ;; esac
		p=$(url_port "$u")
		openssl s_client -connect "$h:$p" -servername "$h" </dev/null 2>/dev/null | openssl x509 >"$work/site.pem" 2>/dev/null || true
		if [ ! -s "$work/site.pem" ]; then
			problem "Could not read the certificate of $h." "See docker compose logs proxy."
			continue
		fi
		end=$(openssl x509 -in "$work/site.pem" -noout -enddate | cut -d= -f2)
		if ! cert_covers "$work/site.pem" "$h"; then
			problem "The certificate of $h does not cover $h." "Check the certificate settings: $DOCS/install/production/#3-choose-the-certificates."
		elif ! openssl x509 -in "$work/site.pem" -noout -checkend 0 >/dev/null; then
			problem "The certificate of $h expired on $end." "Renew it; see docker compose logs proxy."
		elif ! openssl x509 -in "$work/site.pem" -noout -checkend "$margin" >/dev/null; then
			case "$tls" in
			custom) todo="Renew certs/cert.pem, then run docker compose restart proxy." ;;
			external) todo="Renew it on the proxy in front." ;;
			*) todo="Caddy renews it 30 days before: see docker compose logs proxy for what stops it." ;;
			esac
			problem "The certificate of $h expires on $end, in less than $margin_text." "$todo"
		else
			ok "The certificate of $h is valid until $end."
		fi
	done
}

# in_proxy ARGS: runs ARGS in the proxy container, which is on the network of
# the API and has wget.
in_proxy() { compose exec -T proxy "$@" 2>/dev/null; }

check_signin() {
	step "Sign-in"
	if compose config --services | grep -qx zitadel-api; then
		issuer=$(env_get AUTH_PUBLIC_URL)
		host=$(url_hostport "$issuer")
		# The API calls Zitadel on the internal network with the public host name.
		if in_proxy wget -q -T 10 -O- --header "Host: $host" http://zitadel-api:8080/.well-known/openid-configuration | grep -q '"issuer"' &&
			in_proxy wget -q -T 10 -O- --header "Host: $host" http://zitadel-api:8080/oauth/v2/keys | grep -q '"keys"'; then
			ok "The bundled Zitadel serves the configuration and the keys of $issuer."
		else
			problem "The API cannot read the configuration or the keys of the bundled Zitadel." \
				"See docker compose logs zitadel-api; ZITADEL_DOMAIN must be the host of AUTH_PUBLIC_URL."
		fi
	else
		issuer=$(env_get RUALENS_OIDC_ISSUER)
		issuer=${issuer%/}
		conf=$(in_proxy wget -q -T 10 -O- "$issuer/.well-known/openid-configuration" || true)
		jwks=$(printf '%s' "$conf" | tr ',' '\n' | sed -n 's/.*"jwks_uri"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)
		if [ -z "$jwks" ]; then
			problem "The API cannot read the OpenID configuration of $issuer." \
				"Check RUALENS_OIDC_ISSUER, and that the server reaches the provider (DNS, firewall, proxy)."
		elif in_proxy wget -q -T 10 -O- "$jwks" | grep -q '"keys"'; then
			ok "The API reads the configuration and the keys of $issuer."
		else
			problem "The API cannot read the keys of $issuer at $jwks." "Check that the server reaches the provider."
		fi
	fi
}

check_services() {
	step "Database and queue"
	if compose exec -T api /usr/local/bin/rualens healthcheck >/dev/null 2>&1; then
		ok "The API reaches PostgreSQL."
	else
		problem "The API does not answer or does not reach PostgreSQL." "See docker compose logs api postgres."
	fi
	if [ "$(compose exec -T valkey valkey-cli ping 2>/dev/null | tr -d '\r')" = PONG ]; then
		ok "Valkey answers."
	else
		problem "Valkey does not answer." "See docker compose logs valkey."
	fi
	applied=$(compose exec -T postgres psql -U postgres -d rualens -tAc \
		"SELECT max(version_id) FROM goose_db_version WHERE is_applied" 2>/dev/null | tr -d '\r' || true)
	latest=$(curl -fsSL "https://api.github.com/repos/$REPO/git/trees/v$ref?recursive=1" 2>/dev/null |
		grep -o '"path": *"core/internal/db/migrations/[0-9]*' | sed 's/.*migrations\/0*//' | sort -n | tail -n 1 || true)
	if [ -z "$applied" ]; then
		problem "The schema version of the database cannot be read." "See docker compose logs api postgres."
	elif [ -z "$latest" ]; then
		say "  - Schema version $applied; the latest of $ref could not be read."
	elif [ "$applied" -lt "$latest" ]; then
		problem "The database has schema $applied, release $ref needs $latest." "Restart the API, which applies the migrations: docker compose up -d api."
	else
		ok "The database schema is up to date ($applied)."
	fi
}

check_disk() {
	step "Disk"
	# shellcheck disable=SC2046 # the fields of df's line
	set -- $(in_proxy df -P /data | tail -n 1)
	if [ $# -lt 4 ]; then
		say "  - The free space of Docker's data could not be read."
		return 0
	fi
	free=$(($4 * 100 / $2))
	if [ "$free" -lt 10 ]; then
		problem "Docker's data has $free% free space ($(($4 / 1048576)) GB)." "Free space, or move Docker's data to a larger disk, before PostgreSQL stops."
	else
		ok "Docker's data has $free% free space ($(($4 / 1048576)) GB)."
	fi
}

check_stack() {
	check_containers
	check_addresses
	check_signin
	check_services
	check_disk
}

check_main() {
	[ -f .env ] || die "no .env in $PWD: run the check in the installation folder, or give it with --dir."
	work=$(mktemp -d)
	trap 'rm -rf "${work:?}"' EXIT
	check_version
	if [ "$scope" != stack ]; then
		check_files || true
		check_compose
		check_images
	fi
	[ "$scope" = files ] || check_stack
	[ -z "$target" ] || check_target
	echo
	if [ "$problems" -eq 0 ]; then
		say "$(paint 32 "The installation matches release $ref.")"
		return 0
	fi
	say "$(paint 31 "Problems found: $problems.")"
	return 1
}

if [ "$action" = check ]; then
	if [ "$dir_set" = no ]; then
		here=$(cd "$(dirname "$0")" 2>/dev/null && pwd || echo .)
		if [ -f "$here/.env" ]; then dir=$here; else dir=.; fi
	fi
	cd "$dir" 2>/dev/null || die "$dir does not exist."
	if check_main; then exit 0; else exit 1; fi
fi

if [ "$yes" != yes ] && [ -t 1 ] && (: </dev/tty) 2>/dev/null; then
	interactive=yes
fi

# --- Backup and restore ----------------------------------------------------------

# wait_ready SERVICE: waits until bootstrap has finished, or the API is
# healthy, for up to 10 minutes.
wait_ready() {
	printf '  Waiting for %s' "$1"
	i=0
	while :; do
		if [ "$1" = bootstrap ]; then
			state=$(compose ps -a --format '{{.State}} {{.ExitCode}}' bootstrap 2>/dev/null || true)
		else
			state=$(compose ps --format '{{.Health}}' "$1" 2>/dev/null || true)
			[ "$state" != healthy ] || state="exited 0"
		fi
		# Then every service with a health check is healthy too.
		if [ "$state" = "exited 0" ] && ! compose ps --format '{{.Health}}' 2>/dev/null | grep -q starting; then
			break
		fi
		i=$((i + 5))
		if [ "$i" -ge 600 ]; then
			printf '\n'
			compose logs --tail 30 "$1" >&2 || true
			die "$1 did not finish within 10 minutes; see the logs above and $DOCS/install/production/."
		fi
		printf '.'
		sleep 5
	done
	printf '\n'
}

# The services and volumes a backup holds.
BACKUP_VOLUMES='zitadel-bootstrap caddy-data'

project_name() { compose config 2>/dev/null | sed -n 's/^name: *//p' | head -n 1; }

# The PostgreSQL image of the stack, already on this machine, has the tar that
# copies the volumes.
tool_image() { compose config --images | grep '^postgres:' | head -n 1; }

psql_exec() { compose exec -T postgres psql -U postgres -v ON_ERROR_STOP=1 -tA "$@"; }

backup_main() {
	[ -f .env ] || die "no .env in $PWD: run the backup in the installation folder, or give it with --dir."
	case "$keep" in '' | *[!0-9]*) [ -z "$keep" ] || die "--keep is a number." ;; esac
	[ "$(compose ps --format '{{.State}}' postgres 2>/dev/null)" = running ] ||
		die "PostgreSQL is not running: start RuaLens with docker compose up -d first."
	mkdir -p "$backup_dir" || die "cannot create $backup_dir."
	backup_dir=$(cd "$backup_dir" && pwd)
	version=$(env_get RUALENS_VERSION)
	project=$(project_name)
	stamp=$(date -u +%Y%m%d-%H%M%S)
	name=rualens-backup-$version-$stamp.tar.gz

	umask 077
	work=$(mktemp -d "$backup_dir/.rualens-backup.XXXXXX")
	trap 'rm -rf "${work:?}"' EXIT
	step "Backing up RuaLens $version"

	dbs=''
	for db in rualens zitadel; do
		[ "$(psql_exec -c "SELECT 1 FROM pg_database WHERE datname = '$db'")" = 1 ] || continue
		compose exec -T postgres pg_dump -U postgres -Fc "$db" >"$work/$db.dump" ||
			die "could not dump the $db database."
		dbs="$dbs $db"
		ok "Database $db"
	done

	# The deploy folder, without the backups when they are kept inside it.
	if [ "$backup_dir" = "$PWD" ]; then
		tar -czf "$work/deploy.tar.gz" --exclude='./rualens-backup-*' --exclude='./.rualens-backup.*' .
	else
		case "$backup_dir" in
		"$PWD"/*) tar -czf "$work/deploy.tar.gz" --exclude="./${backup_dir#"$PWD"/}" . ;;
		*) tar -czf "$work/deploy.tar.gz" . ;;
		esac
	fi
	ok "Files of $PWD, .env included"

	vols=''
	for v in $BACKUP_VOLUMES; do
		docker volume inspect "${project}_$v" >/dev/null 2>&1 || continue
		docker run --rm --entrypoint sh -v "${project}_$v:/data:ro" -v "$work:/backup" "$(tool_image)" \
			-c "tar -czf /backup/$v.tar.gz -C /data ." || die "could not back up the $v volume."
		vols="$vols $v"
		ok "Volume $v"
	done

	{
		echo "version=$version"
		echo "date=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
		echo "project=$project"
		echo "databases=${dbs# }"
		echo "volumes=${vols# }"
	} >"$work/backup-info"
	(cd "$work" && make_manifest)
	tar -czf "$backup_dir/$name.tmp" -C "$work" .
	mv "$backup_dir/$name.tmp" "$backup_dir/$name"
	chmod 600 "$backup_dir/$name"
	ok "Wrote $backup_dir/$name ($(du -h "$backup_dir/$name" | cut -f1)), readable by its owner only"

	if [ -n "$keep" ] && [ "$keep" -gt 0 ]; then
		# shellcheck disable=SC2012 # the names are ours, without spaces
		ls -1t "$backup_dir"/rualens-backup-*.tar.gz 2>/dev/null | tail -n +"$((keep + 1))" | while IFS= read -r old; do
			rm -f "${old:?}"
			ok "Removed $(basename "$old")"
		done
	fi
	say
	say "  The backup holds .env: with it, it gives access to every mailbox connected to RuaLens."
	say "  Copy it off this server and keep it safe. Restore it with: install.sh --restore FILE"
}

info() { sed -n "s/^$1=//p" "$work/backup-info"; }

# The steps of a restore; a failed one is reported with those done and those
# left.
steps="stop files postgres databases volumes start"
done_steps=''
current=''
run_step() { current=$1; }
end_step() {
	done_steps="$done_steps $current"
	current=''
}
restore_report() {
	status=$?
	rm -rf "${work:?}"
	if [ "$status" -eq 0 ] || [ -z "$current" ]; then return 0; fi
	say >&2
	say "The restore stopped at: $current." >&2
	[ -z "$done_steps" ] || say "Done:$done_steps." >&2
	say "Not done: $current${steps#*"$current"}." >&2
	say "Fix the error above and run the restore again." >&2
}

restore_main() {
	[ -f "$restore_file" ] || die "$restore_file does not exist."
	restore_file=$(abspath "$restore_file")
	work=$(mktemp -d)
	trap 'rm -rf "${work:?}"' EXIT

	step "Checking the backup"
	tar -xzf "$restore_file" -C "$work" 2>/dev/null || die "$restore_file is not a RuaLens backup, or it is damaged."
	if [ ! -f "$work/MANIFEST" ] || [ ! -f "$work/backup-info" ]; then die "$restore_file is not a RuaLens backup."; fi
	(cd "$work" && sha256_check) || die "the files of $restore_file do not match its manifest: it is damaged or changed."
	bversion=$(info version)
	dbs=$(info databases)
	vols=$(info volumes)
	mkdir -p "$work/deploy"
	tar -xzf "$work/deploy.tar.gz" -C "$work/deploy" 2>/dev/null || die "the files of the backup do not extract."
	if [ ! -f "$work/deploy/.env" ] || [ ! -f "$work/deploy/compose.yml" ]; then
		die "the backup has no .env or compose.yml: it cannot be restored."
	fi
	case " $dbs " in *" rualens "*) ;; *) die "the backup has no rualens database." ;; esac
	ok "RuaLens $bversion, backed up on $(info date)"

	if [ -f "$dir/.env" ]; then
		mode=existing
		cd "$dir"
		version=$(env_get RUALENS_VERSION)
		[ "$version" = "$bversion" ] ||
			die "this installation runs $version, the backup is of $bversion: install RuaLens $bversion first, or restore in an empty folder."
	elif [ -n "$(ls -A "$dir" 2>/dev/null)" ]; then
		die "$dir is not empty and has no .env: restore in an empty folder, or in the installation folder."
	else
		mode=new
		project=$(sed -n 's/^name: *//p' "$work/deploy/compose.yml" | head -n 1)
		project=${COMPOSE_PROJECT_NAME:-${project:-rualens}}
		if [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$project")$(docker volume ls -q --filter "label=com.docker.compose.project=$project")" ]; then
			die "Docker already has the containers or volumes of another RuaLens installation (Compose project $project): restore in its folder."
		fi
	fi
	dir=$(mkdir -p "$dir" && cd "$dir" && pwd) || die "cannot create $dir."
	cd "$dir"

	step "Restoring"
	say "  This replaces, in $dir:"
	say "    the files of the folder, .env included, with those of the backup"
	for db in $dbs; do say "    the $db database"; done
	for v in $vols; do say "    the $v volume"; done
	if [ "$yes" != yes ]; then
		[ "$interactive" = yes ] || die "run the restore in a terminal to confirm it, or add --yes. Nothing was changed."
		go=''
		ask_yn go "Replace them?" no
		[ "$go" = yes ] || { say "Nothing was changed."; exit 1; }
	fi

	trap restore_report EXIT

	run_step stop
	if [ "$mode" = existing ]; then
		compose stop >/dev/null 2>&1 || die "could not stop RuaLens."
		ok "Stopped RuaLens"
	fi
	end_step

	run_step files
	(cd "$work/deploy" && tar -cf - .) | tar -xpf - -C "$dir"
	chmod 600 .env
	ok "Restored the files and .env"
	end_step

	run_step postgres
	project=$(project_name)
	compose up --no-start >/dev/null 2>&1 || die "could not create the containers."
	compose up -d postgres >/dev/null 2>&1 || die "could not start PostgreSQL."
	i=0
	until [ "$(compose ps --format '{{.Health}}' postgres 2>/dev/null)" = healthy ]; do
		i=$((i + 2))
		[ "$i" -lt 120 ] || die "PostgreSQL did not start."
		sleep 2
	done
	ok "Started PostgreSQL"
	end_step

	run_step databases
	for db in $dbs; do
		pw=$(env_get "$(printf '%s' "$db" | tr '[:lower:]' '[:upper:]')_DB_PASSWORD")
		# The roles take the passwords of the restored .env.
		psql_exec -v pw="$pw" >/dev/null <<EOF || die "could not recreate the $db database."
SELECT format('CREATE ROLE %I LOGIN', '$db') WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '$db')\gexec
ALTER ROLE $db PASSWORD :'pw';
DROP DATABASE IF EXISTS $db WITH (FORCE);
CREATE DATABASE $db OWNER $db;
EOF
		compose exec -T postgres pg_restore -U postgres -d "$db" --exit-on-error <"$work/$db.dump" ||
			die "could not restore the $db database."
		ok "Restored the $db database"
	done
	end_step

	run_step volumes
	image=$(tool_image)
	for v in $vols; do
		docker run --rm --entrypoint sh -v "${project}_$v:/data" -v "$work:/backup:ro" "$image" \
			-c "find /data -mindepth 1 -delete && tar -xzf /backup/$v.tar.gz -C /data" ||
			die "could not restore the $v volume."
		ok "Restored the $v volume"
	done
	end_step

	run_step start
	# A new bootstrap container, so its result is that of this start.
	compose rm -fs bootstrap >/dev/null 2>&1 || true
	compose up -d >/dev/null 2>&1 || { compose up -d; die "the stack did not start."; }
	if compose config --services | grep -qx bootstrap; then wait_ready bootstrap; else wait_ready api; fi
	ok "RuaLens is running."
	end_step
	say
	say "  Restored RuaLens $bversion from $(basename "$restore_file")."
}

if [ "$action" = backup ] || [ "$action" = restore ]; then
	if [ "$dir_set" = no ]; then
		here=$(cd "$(dirname "$0")" 2>/dev/null && pwd || echo .)
		if [ -f "$here/.env" ]; then
			dir=$here
		elif [ -f .env ]; then
			dir=.
		elif [ "$action" = restore ]; then
			dir=./rualens
		else
			dir=.
		fi
	fi
	if [ "$action" = backup ]; then
		case "$backup_dir" in /*) ;; *) backup_dir=$(pwd)/$backup_dir ;; esac
		cd "$dir" 2>/dev/null || die "$dir does not exist."
		backup_main
	else
		restore_main
	fi
	exit 0
fi

# --- Where the files come from ---------------------------------------------------

# Next to a compose.yml (a clone's deploy folder, or an extracted bundle), the
# script installs in place with those files.
here=$(cd "$(dirname "$0")" 2>/dev/null && pwd || echo .)
source=download
if [ -n "$bundle" ]; then
	[ -f "$bundle" ] || die "$bundle does not exist."
	bundle=$(cd "$(dirname "$bundle")" && pwd)/$(basename "$bundle")
	source=bundle
elif [ -f "$here/compose.yml" ] && [ -f "$here/.env.example" ]; then
	source=local
	[ "$dir_set" = yes ] && [ "$(cd "$dir" 2>/dev/null && pwd)" != "$here" ] &&
		die "this script is in an installation folder, $here, and installs there: run it without --dir, or run a downloaded install.sh."
	dir=$here
	if [ -f "$here/.env" ]; then
		say "RuaLens is already installed in $here."
		say "Run ./install.sh --check to check it, and see $DOCS/upgrade/ to upgrade it."
		exit 1
	fi
fi
[ -n "$dir" ] || dir=./rualens

if [ -z "$version" ]; then
	if [ "$source" = local ] && [ -f "$dir/VERSION" ]; then
		version=$(cat "$dir/VERSION")
	elif [ "$source" = local ] && tag=$(git -C "$dir" describe --tags --exact-match 2>/dev/null); then
		version=${tag#v}
	elif [ "$source" = bundle ]; then
		version=$(tar -xzOf "$bundle" ./VERSION 2>/dev/null) || die "$bundle is not a RuaLens deploy bundle."
	else
		version=$(latest_version) || true
		[ -n "$version" ] || die "could not read the latest release from $RELEASES_URL; give one with --version."
		[ "$source" = local ] && local_untagged=yes
	fi
fi

[ "$interactive" = yes ] && banner "$version"

# --- Prerequisites -------------------------------------------------------------

step "Checking this computer"
os=$(uname -s)
arch=$(uname -m)
case "$os" in Linux | Darwin) ;; *) die "RuaLens installs on Linux or macOS, not $os." ;; esac
case "$arch" in x86_64 | amd64 | aarch64 | arm64) ;; *) die "RuaLens images exist for amd64 and arm64, not $arch." ;; esac
ok "$os on $arch"
for c in curl openssl tar; do
	command -v "$c" >/dev/null 2>&1 || die "$c is required."
done
command -v sha256sum >/dev/null 2>&1 || command -v shasum >/dev/null 2>&1 || die "sha256sum or shasum is required."
command -v docker >/dev/null 2>&1 || die "Docker is required: see https://docs.docker.com/engine/install/."
if ! err=$(docker info 2>&1 >/dev/null); then
	case "$err" in
	*"permission denied"*) die "this user cannot use Docker: add it to the docker group, or run the script with sudo." ;;
	*) die "Docker is not running." ;;
	esac
fi
cv=$(docker compose version --short 2>/dev/null) || die "Docker Compose is required: see https://docs.docker.com/compose/install/."
cv=${cv#v}
cv=${cv%%[-+]*}
version_ge "$cv" "$MIN_COMPOSE" || die "Docker Compose $MIN_COMPOSE or later is required, this is $cv."
ok "Docker $(docker version --format '{{.Server.Version}}' 2>/dev/null), Compose $cv"
# compose.yml names the Compose project, so a second installation would share
# the containers and volumes, and the data, of the first.
project=${COMPOSE_PROJECT_NAME:-rualens}
if [ -n "$(docker ps -aq --filter "label=com.docker.compose.project=$project")$(docker volume ls -q --filter "label=com.docker.compose.project=$project")" ]; then
	die "Docker already has the containers or volumes of a RuaLens installation (Compose project $project). Run install.sh --check in its folder; remove it before installing RuaLens again on this machine."
fi
if [ "$source" != local ] && [ -e "$dir" ] && [ -n "$(ls -A "$dir" 2>/dev/null)" ]; then
	if [ -f "$dir/.env" ]; then
		say "RuaLens is already installed in $dir."
		say "Run $dir/install.sh --check to check it, and see $DOCS/upgrade/ to upgrade it."
		exit 1
	fi
	die "$dir is not empty: choose another folder with --dir."
fi

# --- Questions ---------------------------------------------------------------------

[ "$interactive" = yes ] && step "Questions (press Enter for the default)"

if [ "$source" != local ] && [ "$dir_set" = no ]; then
	answer_dir=''
	ask answer_dir "Installation folder" "$dir"
	dir=$answer_dir
fi
if [ -z "$mode" ]; then
	if [ "$interactive" = yes ]; then
		ask_yn try "Try RuaLens on this computer only? Answer n for a server with a domain name." no
		if [ "$try" = yes ]; then mode=local; else mode=server; fi
	else
		mode=server
	fi
fi

if [ "$mode" = local ]; then
	[ -z "$app_url$auth_url$tls$cert$key$http_port" ] || die "--local cannot be combined with --url, --auth-url, --tls, --cert, --key or --http-port."
	http_port=8080
	app_url=http://localhost:$http_port
	auth_url=http://auth.localhost:$http_port
	tls=auto
else
	ask app_url "App URL, e.g. https://dmarc.example.com"
	if [ -n "$app_url" ]; then
		app_url=$(normalize_url "$app_url")
	fi
	if [ "$external_idp" != yes ] && [ "$interactive" = yes ]; then
		ask_yn bundled "Sign in with the bundled Zitadel? Answer n for an external OIDC provider such as Entra ID or Keycloak." yes
		[ "$bundled" = yes ] || external_idp=yes
	fi
	if [ "$external_idp" != yes ] && [ -n "$app_url" ]; then
		h=$(url_host "$app_url")
		case "$h" in
		*.*.*) parent=${h#*.} ;;
		*) parent=$h ;;
		esac
		p=$(url_port "$app_url")
		suffix=
		[ "$p" = 443 ] || suffix=:$p
		ask auth_url "Sign-in URL" "https://auth.$parent$suffix"
		auth_url=$(normalize_url "$auth_url")
	fi
	if [ "$interactive" = yes ] && [ -z "$tls" ]; then
		say "Certificates: auto (Let's Encrypt, the names must be public), custom (your own certificate),"
		say "external (another proxy in front terminates TLS) or internal (a local authority, for internal networks)."
	fi
	ask tls "Certificates" auto
	case "$tls" in auto | custom | external | internal) ;; *) die "certificates are auto, custom, external or internal." ;; esac
	if [ "$tls" = custom ]; then
		ask cert "Certificate chain file (cert.pem)"
		ask key "Private key file (key.pem)"
	fi
	if [ "$tls" = external ]; then
		ask http_port "Port the proxy in front forwards to" 8080
	else
		[ -n "$http_port" ] || http_port=80
	fi
fi

if [ "$external_idp" = yes ]; then
	ask oidc_issuer "Issuer URL of the OIDC provider"
	ask oidc_client_id "Client ID of the RuaLens web app at the provider"
	ask oidc_audiences "Extra accepted audiences, comma-separated (optional)"
	ask admin_email "Email of your account at the provider"
elif [ "$mode" = local ]; then
	ask admin_email "Administrator's email" admin@example.com
else
	ask admin_email "Administrator's email"
fi

if [ "$source" = download ] && [ "$version_set" = no ]; then
	answer_version=''
	ask answer_version "Version" "$version"
	version=${answer_version#v}
	printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$' || die "$version is not a release such as 0.12.0."
fi
ask_yn verify "Verify the signatures of the bundle and the images?" "$( [ "$no_verify" = yes ] && echo no || echo yes)"
[ "$verify" = yes ] || no_verify=yes
ask_yn start "Start RuaLens when installed?" "$( [ "$no_start" = yes ] && echo no || echo yes)"
[ "$start" = yes ] || no_start=yes

# --- Checks of the answers ---------------------------------------------------------

missing=
[ "$mode" = server ] && [ -z "$app_url" ] && missing="$missing --url"
[ "$tls" = custom ] && [ -z "$cert" ] && missing="$missing --cert"
[ "$tls" = custom ] && [ -z "$key" ] && missing="$missing --key"
[ "$external_idp" = yes ] && [ -z "$oidc_issuer" ] && missing="$missing --oidc-issuer"
[ "$external_idp" = yes ] && [ -z "$oidc_client_id" ] && missing="$missing --oidc-client-id"
[ -z "$admin_email" ] && missing="$missing --admin-email"
if [ -n "$missing" ]; then
	echo "Missing options:$missing" >&2
	echo "Nothing was written. Run the script in a terminal to answer questions, or see --help." >&2
	exit 2
fi

case "$admin_email" in *@*.* | *@localhost) ;; *) die "$admin_email is not an email address." ;; esac
case "$admin_email" in *[[:space:]\'\"]*) die "$admin_email is not an email address." ;; esac
if [ -n "$admin_password" ]; then
	[ "${#admin_password}" -ge 12 ] || die "the administrator's password needs at least 12 characters."
	case "$admin_password" in *[A-Z]*) ;; *) die "the administrator's password needs an upper case letter." ;; esac
	case "$admin_password" in *[a-z]*) ;; *) die "the administrator's password needs a lower case letter." ;; esac
	case "$admin_password" in *[0-9]*) ;; *) die "the administrator's password needs a digit." ;; esac
	case "$admin_password" in *[!A-Za-z0-9]*) ;; *) die "the administrator's password needs a symbol." ;; esac
	case "$admin_password" in *\'*) die "the administrator's password cannot contain a single quote." ;; esac
fi
case "$oidc_issuer$oidc_client_id$oidc_audiences" in *\'*) die "the OIDC settings cannot contain a single quote." ;; esac
[ -z "$oidc_issuer" ] || case "$oidc_issuer" in https://*) ;; *) die "the issuer URL must start with https://." ;; esac

if [ "$mode" = server ]; then
	case "$app_url" in https://*) ;; *) die "the app URL must start with https:// (use --local to try RuaLens over HTTP)." ;; esac
	app_host=$(url_host "$app_url")
	https_port=$(url_port "$app_url")
	if [ -z "$app_host" ] || ! valid_port "$https_port"; then die "$app_url is not a valid URL."; fi
	if [ "$external_idp" != yes ]; then
		case "$auth_url" in https://*) ;; *) die "the sign-in URL must start with https://." ;; esac
		auth_host=$(url_host "$auth_url")
		[ "$auth_host" != "$app_host" ] || die "the app and the sign-in URL need different host names."
		[ "$(url_port "$auth_url")" = "$https_port" ] || die "the app and the sign-in URL must use the same port."
	fi
	valid_port "$http_port" || die "$http_port is not a port number."
	if [ "$tls" = custom ]; then
		[ -f "$cert" ] || die "$cert does not exist."
		[ -f "$key" ] || die "$key does not exist."
		cert=$(abspath "$cert")
		key=$(abspath "$key")
		openssl x509 -in "$cert" -noout 2>/dev/null || die "$cert is not a PEM certificate."
		for h in "$app_host" ${auth_host:+"$auth_host"}; do
			cert_covers "$cert" "$h" || die "$cert does not cover $h."
		done
		openssl x509 -in "$cert" -noout -checkend 0 >/dev/null 2>&1 || die "$cert has expired."
		[ "$(openssl x509 -in "$cert" -noout -pubkey 2>/dev/null)" = "$(openssl pkey -in "$key" -pubout 2>/dev/null)" ] ||
			die "$key is not the private key of $cert."
	fi
fi

if [ "$source" = download ] || [ "$source" = bundle ]; then
	case "$dir" in /*) ;; *) dir=$(pwd)/${dir#./} ;; esac
	if [ -e "$dir" ] && [ -n "$(ls -A "$dir" 2>/dev/null)" ]; then
		die "$dir is not empty: choose another folder with --dir."
	fi
fi

# Ports and names
step "Checking the ports and names"
# Compose always publishes PROXY_HTTPS_PORT; it stays 8443 unless the proxy
# serves HTTPS itself.
proxy_https_port=8443
[ "$mode" = server ] && [ "$tls" != external ] && proxy_https_port=$https_port
ports="$http_port $proxy_https_port"
[ "$http_port" != "$proxy_https_port" ] || die "the HTTP and HTTPS ports must differ."
for p in $ports; do
	if port_in_use "$p"; then
		die "port $p is in use by another program."
	fi
done
ok "Ports $(printf '%s' "$ports" | sed 's/ /, /') are free."
if [ "$mode" = server ] && [ "$tls" != external ]; then
	check_dns "$app_host"
	[ -z "${auth_host:-}" ] || check_dns "$auth_host"
fi

if [ "$interactive" = yes ]; then
	step "Summary"
	say "  Folder:        $dir"
	say "  Version:       $version"
	say "  App URL:       $app_url"
	if [ "$external_idp" = yes ]; then
		say "  Sign-in:       $oidc_issuer"
	else
		say "  Sign-in URL:   $auth_url"
	fi
	[ "$mode" = server ] && say "  Certificates:  $tls"
	say "  Administrator: $admin_email"
	ask_yn go "Install?" yes
	[ "$go" = yes ] || { say "Nothing was written."; exit 1; }
fi

# --- Files ---------------------------------------------------------------------------

work=$(mktemp -d)
created_dir=no
wrote_env=no
started=no
# An installation that fails before starting removes what it wrote, the folder
# it created or .env and the certificates, so it can be run again.
cleanup() {
	status=$?
	rm -rf "${work:?}"
	if [ "$status" -eq 0 ] || [ "$started" = yes ]; then return 0; fi
	if [ "$created_dir" = yes ]; then
		rm -rf "${dir:?}"
		say "Removed $dir." >&2
	elif [ "$wrote_env" = yes ]; then
		rm -f "${dir:?}/.env" "${dir:?}/.env.tmp"
		[ "$tls" != custom ] || rm -f "${dir:?}/certs/cert.pem" "${dir:?}/certs/key.pem"
		say "Removed the .env it wrote in $dir." >&2
	fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [ "$source" != local ]; then
	step "Getting RuaLens $version"
	name=rualens-deploy-$version.tar.gz
	if [ "$source" = download ]; then
		base=https://github.com/$REPO/releases/download/v$version
		curl -fsSL -o "$work/$name" "$base/$name" ||
			die "could not download $base/$name: does release $version exist?"
		curl -fsSL -o "$work/$name.sigstore.json" "$base/$name.sigstore.json" ||
			die "could not download the signature of the bundle."
		ok "Downloaded $name"
	else
		cp "$bundle" "$work/$name"
		[ ! -f "$bundle.sigstore.json" ] || cp "$bundle.sigstore.json" "$work/$name.sigstore.json"
	fi
	if [ "$no_verify" = yes ]; then
		warn "The signature of the bundle is not verified."
	else
		[ -f "$work/$name.sigstore.json" ] || die "$bundle.sigstore.json is missing: download it next to the bundle, or use --no-verify."
		(cd "$work" && verify_blob "$name") ||
			die "the signature of $name does not verify: it was not published by the release workflow of $REPO for v$version."
		ok "The bundle is signed by the release workflow of v$version."
	fi
	mkdir -p "$work/files"
	tar -xzf "$work/$name" -C "$work/files"
	[ -f "$work/files/MANIFEST" ] || die "$name has no MANIFEST."
	(cd "$work/files" && sha256_check) || die "the files of $name do not match its MANIFEST."
	[ "$(cat "$work/files/VERSION")" = "$version" ] || die "$name is the bundle of $(cat "$work/files/VERSION"), not $version."
	ok "Every file matches the manifest."
	mkdir -p "$dir"
	created_dir=yes
	cp -R "$work/files/." "$dir/"
	ok "Copied the files to $dir"
elif [ -f "$dir/MANIFEST" ]; then
	(cd "$dir" && sha256_check) || die "the files in $dir do not match its MANIFEST."
fi
[ "${local_untagged:-}" = yes ] && warn "The files in $dir are not those of a release; the images of $version are used."

cd "$dir"
for f in install.sh setup.sh proxy-entrypoint.sh postgres/init.sh; do
	[ ! -f "$f" ] || chmod 755 "$f"
done

step "Writing the settings"
if [ -z "$admin_password" ] && [ "$external_idp" != yes ]; then
	admin_password="$(rand 20)Aa1!"
	generated_password=yes
fi
if [ "$mode" = local ]; then
	zitadel_domain=auth.localhost zitadel_port=$http_port zitadel_secure=false zitadel_scheme=http
else
	zitadel_domain=${auth_host:-auth.localhost} zitadel_port=$https_port zitadel_secure=true zitadel_scheme=https
fi
env_value() { # KEY: the value the answers give KEY, or failure
	case "$1" in
	RUALENS_PUBLIC_URL) v=$app_url ;;
	AUTH_PUBLIC_URL) [ -n "$auth_url" ] || return 1; v=$auth_url ;;
	PROXY_HTTP_PORT) v=$http_port ;;
	PROXY_HTTPS_PORT) v=$proxy_https_port ;;
	PROXY_TLS) v=$tls ;;
	ZITADEL_DOMAIN | ZITADEL_EXTERNALPORT | ZITADEL_EXTERNALSECURE | ZITADEL_PUBLIC_SCHEME)
		[ "$external_idp" != yes ] || return 1
		case "$1" in
		ZITADEL_DOMAIN) v=$zitadel_domain ;;
		ZITADEL_EXTERNALPORT) v=$zitadel_port ;;
		ZITADEL_EXTERNALSECURE) v=$zitadel_secure ;;
		*) v=$zitadel_scheme ;;
		esac
		;;
	RUALENS_ADMIN_EMAIL) v=$admin_email ;;
	RUALENS_ADMIN_PASSWORD) [ -n "$admin_password" ] || return 1; v=$admin_password ;;
	RUALENS_OIDC_ISSUER) v=$oidc_issuer ;;
	RUALENS_OIDC_CLIENT_ID) v=$oidc_client_id ;;
	RUALENS_OIDC_AUDIENCES) v=$oidc_audiences ;;
	RUALENS_VERSION) v=$version ;;
	*) return 1 ;;
	esac
	env_quote "$v"
}

umask 077
wrote_env=yes
if [ "$tls" = custom ]; then
	cp "$cert" certs/cert.pem
	cp "$key" certs/key.pem
	chmod 644 certs/cert.pem
	chmod 600 certs/key.pem
	ok "Copied the certificate to certs/"
fi
while IFS= read -r line || [ -n "$line" ]; do
	case "$line" in
	"# COMPOSE_FILE="*)
		if [ "$external_idp" = yes ]; then printf '%s\n' "${line#\# }"; else printf '%s\n' "$line"; fi
		continue
		;;
	[A-Z]*=*)
		k=${line%%=*}
		if v=$(env_value "$k"); then
			printf '%s=%s\n' "$k" "$v"
			continue
		fi
		case "$line" in
		RUALENS_ENCRYPTION_KEY=__GENERATE__) printf '%s\n' "RUALENS_ENCRYPTION_KEY=$(openssl rand -base64 32)"; continue ;;
		ZITADEL_MASTERKEY=__GENERATE__) printf '%s\n' "ZITADEL_MASTERKEY=$(rand 32)"; continue ;;
		RUALENS_ADMIN_PASSWORD=__GENERATE__) printf '%s\n' "RUALENS_ADMIN_PASSWORD="; continue ;;
		*=__GENERATE__) printf '%s\n' "$k=$(rand 40)"; continue ;;
		esac
		;;
	esac
	printf '%s\n' "$line"
done <.env.example >.env.tmp
mv .env.tmp .env
chmod 600 .env
umask 022
ok "Wrote .env, readable by its owner only"

# --- Images ------------------------------------------------------------------------

step "Getting the images"
# Images already on this machine (loaded on a server without internet access,
# or built in CI) are used when they cannot be downloaded.
compose pull --quiet --ignore-pull-failures || true
missing=''
for img in $(compose config --images | sort -u); do
	docker image inspect "$img" >/dev/null 2>&1 || missing="$missing $img"
done
[ -z "$missing" ] || die "could not download$missing."
ok "The images are ready."
if [ "$no_verify" = yes ]; then
	warn "The signatures of the images are not verified."
else
	for img in $(compose config --images | grep "^ghcr.io/$REPO-" | sort -u); do
		ref=$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$img" | grep "^${img%:*}@" | head -n 1)
		[ -n "$ref" ] || die "could not read the digest of $img."
		cosign_run verify "$ref" --certificate-identity "$(identity)" --certificate-oidc-issuer "$CERT_ISSUER" >/dev/null 2>&1 ||
			die "the signature of $img does not verify: it was not published by the release workflow of $REPO for v$version."
		ok "$img is signed by the release workflow of v$version."
	done
fi

# --- Start -------------------------------------------------------------------------

if [ "$no_start" = yes ]; then
	step "Installed in $dir"
	say "Start RuaLens with: cd $dir && docker compose up -d"
else
	step "Starting RuaLens"
	started=yes
	compose up -d --quiet-pull >/dev/null 2>&1 || { compose up -d; die "the stack did not start."; }
	ok "Started the containers"
	if [ "$external_idp" = yes ]; then wait_ready api; else wait_ready bootstrap; fi
	ok "RuaLens is running."
fi

step "Done"
say "  Open:     $app_url"
if [ "$external_idp" = yes ]; then
	say "  Sign in with your account $admin_email at $oidc_issuer."
	say "  Register $app_url/auth/callback as the redirect URI of the client $oidc_client_id,"
	say "  a public client with PKCE: $DOCS/install/sign-in/"
else
	say "  Email:    $admin_email"
	if [ "${generated_password:-}" = yes ]; then
		say "  Password: $admin_password"
		say "  (also in .env as RUALENS_ADMIN_PASSWORD; change it after signing in)"
	else
		say "  Password: the one you chose"
	fi
fi
if [ "$tls" = internal ] && [ "$mode" = server ]; then
	say
	say "  Browsers warn until they trust the local authority: $DOCS/install/production/#trust-the-local-authority"
fi
if [ "$tls" = external ]; then
	say
	say "  Forward both names from the proxy in front to port $http_port of this server:"
	say "  $DOCS/install/production/#behind-an-existing-reverse-proxy"
fi
say
say "  Back up $dir/.env with the databases: without it the data cannot be read."
say "  $DOCS/upgrade/backups/"
[ "$warnings" -eq 0 ] || say "  See the warnings above."
