#!/usr/bin/env bash
# Privileged qualification on a disposable Linux host, run as REAL root.
#
# Some suites cannot pass anywhere else and must be executed explicitly:
#   - internal/agent runtime layout asserts uid-0 ownership of
#     /run-style directories (auto-created dirs end up owned by the
#     invoking user otherwise);
#   - tests/integration creates network namespaces via `ip netns add`
#     (mount --make-shared on /run/netns needs CAP_SYS_ADMIN in the
#     initial user namespace);
#   - tests/integration real-dial PPPoE/L2TP drives setuid pppd, which
#     is ineffective inside the rootless user namespace used by
#     scripts/check-linux-isolated.sh.
#
# The runner puts itself into a PRIVATE mount + network namespace so
# the host networking, /run state and management interfaces are never
# touched: namespaces, sockets and /run/netns handles created during
# the run are destroyed when the runner exits. It installs nothing and
# restarts no services.
set -euo pipefail
[[ $(uname -s) == Linux ]] || { printf '%s\n' 'Linux only.' >&2; exit 1; }
[[ $(id -u) == 0 ]] || {
  printf '%s\n' 'Run as real root (sudo). The suites below assert uid-0 ownership, create network namespaces, or drive setuid pppd.' >&2
  exit 1
}
command -v go >/dev/null
command -v unshare >/dev/null
command -v ip >/dev/null
TASK_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
EVIDENCE="${DUCKOS_PRIVILEGED_EVIDENCE:-$TASK_ROOT/.cache/privileged-$(date +%Y%m%dT%H%M%S)}"
mkdir -p "$EVIDENCE"
git -C "$TASK_ROOT" rev-parse HEAD >"$EVIDENCE/source.txt" 2>/dev/null || true
git -C "$TASK_ROOT" status --porcelain >>"$EVIDENCE/source.txt" 2>/dev/null || true

# Verify the outer namespace identity BEFORE entering the disposable one.
TASK_HOST_NETNS=$(readlink /proc/self/ns/net)
export TASK_HOST_NETNS TASK_ROOT EVIDENCE

exec unshare --mount --net bash -s -- "$@" <<'DUCKOS_PRIVILEGED'
set -euo pipefail
# Safety: the test process must sit in a disposable namespace.
[[ $(readlink /proc/self/ns/net) != "$TASK_HOST_NETNS" ]] || { echo 'refusing: still in the host network namespace' >&2; exit 1; }
if init=$(readlink /proc/1/ns/net 2>/dev/null); then
  [[ $(readlink /proc/self/ns/net) != "$init" ]] || { echo 'refusing: PID 1 network namespace' >&2; exit 1; }
fi
mount --make-rprivate /
mkdir -p /run/netns
mount -t tmpfs tmpfs /run/netns
ip link set lo up
cd "$TASK_ROOT"
# The disposable network namespace has no connectivity: build from the
# invoking user's module/build caches and refuse any proxy fetch. The
# rootless runner (check-linux-isolated.sh) enforces the same hermetic
# rule via GOPROXY=off.
export GOTOOLCHAIN=local GOPROXY=off
if [[ -n ${SUDO_USER:-} ]]; then
  SUDO_HOME=$(getent passwd "$SUDO_USER" | cut -d: -f6)
  if [[ -n $SUDO_HOME && -d "$SUDO_HOME/go/pkg/mod" ]]; then
    export GOPATH="$SUDO_HOME/go" GOCACHE="${DUCKOS_GO_CACHE:-$SUDO_HOME/.cache/go-build}"
  fi
fi
{
  go version
  go env GOPATH GOCACHE GOPROXY
  readlink /proc/self/ns/net
} >"$EVIDENCE/environment.txt"
printf 'Evidence: %s\n' "$EVIDENCE"
set +e
# -p=1: several suites use fixed namespace names; serialize packages.
# tests/layer_l is deliberately NOT in the default set: its
# PublicEngineAgentChain production tests dial the REAL system
# launcher sockets when run as root — they belong to installed-system
# qualification and run fully as an ordinary host user.
# CA-017 scope boundary: ./internal/qa (live dnsmasq/dhclient
# witness), ./tests/layer_l and ./internal/upnp/frontend (live
# listener witness) belong to the INSTALLED Debian witness gate — no
# runner fakes their prerequisite; the rootless runner records their
# exclusion in its evidence (excluded-suites.txt).
if [[ $# == 0 ]]; then set -- ./internal/agent ./internal/watchdog ./tests/integration ./cmd/duck-agent ./cmd/duck-updater ./cmd/duck-restore; fi
go test -count=1 -timeout 30m -p=1 "$@" 2>&1 | tee "$EVIDENCE/go-test.log"
RC=${PIPESTATUS[0]}
printf '%s\n' "$RC" >"$EVIDENCE/exit-code.txt"
exit "$RC"
DUCKOS_PRIVILEGED
