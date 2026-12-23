#!/usr/bin/env bash
set -euo pipefail
source "$(dirname -- "$0")/env.sh"
# The installer suite reads the real dist manifests for all three targets.
# In CI it runs on the build worker, after make build-all.
check_installer() {
  node --test tests/installer/*.test.mjs
  for TEST in tests/installer/*.test.sh; do bash "$TEST"; done
}
case ${1:-all} in
  --installer) check_installer; exit 0 ;;
  --ci-source|all) ;;
  *) echo "Usage: $0 [--ci-source|--installer]" >&2; exit 2 ;;
esac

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
if [[ ${1:-all} == --ci-source ]]; then
  # On shared runners the identity package can take over ten minutes
  # under the race detector. Leave time for the rest of the 20-minute job.
  go test -race -count=1 -timeout=15m -exec "bash $ROOT/scripts/ci-test-exec.sh" ./...
else
  go test -race -count=1 ./...
fi
npm --prefix web run typecheck
npm --prefix web run format:check
npm --prefix web test
node --test tests/documentation/*.test.mjs
for SCRIPT in scripts/*.sh; do bash -n "$SCRIPT"; done
if [[ ${1:-all} == all ]]; then check_installer; fi
git diff --check
printf 'Checks passed on %s/%s. Linux-only tests skip explicitly on non-Linux hosts.\n' "$(uname -s)" "$(uname -m)"
