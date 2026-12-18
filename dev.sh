#!/bin/sh
# Runs a command in the development container, e.g.: ./dev.sh make check test
[ "$#" -eq 0 ] && set -- bash
exec docker compose -f "$(dirname "$0")/compose.dev.yml" run --rm dev "$@"
