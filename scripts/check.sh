#!/usr/bin/env bash
set -euo pipefail
source "$(dirname -- "$0")/env.sh"
UNFORMATTED=$(gofmt -l cmd internal pkg packaging tests)
[[ -z "$UNFORMATTED" ]] || { printf 'Go formatting required:\n%s\n' "$UNFORMATTED" >&2; exit 1; }
node scripts/schema.mjs --check
go mod verify
go vet ./...
# The cmd/duck-frr-launcher integration tests exercise the real daemon
# (the unit-template flag contract and the SO_PEERCRED gate). They skip
# silently when the binary is absent — which is how the daemon FlagSet
# missing --agent-uid stayed invisible until a fresh install crashed
# the unit (reaccept-9879dae witness). Build the launcher into the
# test PATH on Linux so the suite executes instead of skipping. On
# non-Linux hosts the package does not compile and still skips
# explicitly.
if [[ "$(go env GOOS)" == linux ]]; then
  mkdir -p .cache/bin
  go build -o .cache/bin/duck-frr-launcher ./cmd/duck-frr-launcher
  export PATH="$ROOT/.cache/bin:$PATH"
fi
go test -race -count=1 ./...
npm --prefix web run typecheck
npm --prefix web run format:check
npm --prefix web test
node --test tests/installer/*.test.mjs
node --test tests/documentation/*.test.mjs
for SCRIPT in scripts/*.sh; do bash -n "$SCRIPT"; done
for TEST in tests/installer/*.test.sh; do bash "$TEST"; done
git diff --check
printf 'Checks passed on %s/%s. Linux-only tests skip explicitly on non-Linux hosts.\n' "$(uname -s)" "$(uname -m)"
