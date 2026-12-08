#!/bin/sh
# Fetches the API definitions (proto/, Apache License 2.0) of the Zitadel
# release in ZITADEL_VERSION, from which packages/zitadel-proto generates the
# client code. They are not kept in the repository.
set -eu
cd "$(dirname "$0")/.."
version=$(cat ZITADEL_VERSION)
if [ -f proto/.version ] && [ "$(cat proto/.version)" = "$version" ]; then
  exit 0
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git clone --quiet --depth 1 --branch "$version" --filter=blob:none --sparse https://github.com/zitadel/zitadel.git "$tmp/zitadel"
git -C "$tmp/zitadel" sparse-checkout set proto
rm -rf proto
mv "$tmp/zitadel/proto" proto
echo "$version" > proto/.version
