#!/bin/sh
# Packs the deploy folder of the checked-out commit into
# rualens-deploy-VERSION.tar.gz, with a MANIFEST of the SHA-256 checksums of
# its files, and copies the install script next to it when the commit has one.
#
# Usage: .github/scripts/deploy-bundle.sh VERSION OUT_DIR
#
# Run it at the root of a checkout. Only files tracked by git are packed, with
# the time of the commit, so the same commit always gives the same bundle.
# Needs GNU tar.
set -eu

[ $# -eq 2 ] || { echo "usage: $0 VERSION OUT_DIR" >&2; exit 2; }
version=$1
out=$2
case "$version" in
v*) echo "VERSION is the version without the v, e.g. 0.12.0" >&2; exit 2 ;;
esac

mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

mtime=$(git log -1 --format=%ct)
git archive --format=tar HEAD deploy | tar -xf - -C "$work"
cd "$work/deploy"

printf '%s\n' "$version" > VERSION
find . -type f | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r f; do
	sha256sum "$f"
done > "$work/MANIFEST"
mv "$work/MANIFEST" MANIFEST

tar --sort=name --mtime="@$mtime" --mode=u=rwX,go=rX --owner=0 --group=0 --numeric-owner --format=gnu -cf - . |
	gzip -9n > "$out/rualens-deploy-$version.tar.gz"
if [ -f install.sh ]; then
	cp install.sh "$out/install.sh"
fi

echo "Files in rualens-deploy-$version.tar.gz:"
cat MANIFEST
