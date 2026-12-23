#!/usr/bin/env sh
set -eu

exec go run ./scripts/gen-dev-certs "$@"
