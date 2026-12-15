#!/bin/sh
# Replaced by install.sh, which writes .env, verifies the images and starts
# the stack. This pointer is removed in RuaLens v0.13.
set -eu
cd "$(dirname "$0")"
echo "setup.sh is replaced by install.sh and will be removed in RuaLens v0.13." >&2
echo "Running ./install.sh $*" >&2
exec ./install.sh "$@"
