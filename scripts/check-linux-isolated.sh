#!/usr/bin/env bash
# Noninteractive qualification in a rootless user + mount + network namespace.
# Never run with sudo. This script neither installs nor restarts host services.
set -euo pipefail
export PATH="$PATH:/usr/sbin:/sbin"
[[ $(uname -s) == Linux && $(id -u) != 0 ]] || {
  printf '%s\n' 'Run as an ordinary Linux lab user, without sudo.' >&2; exit 1;
}
for task_tool in go unshare mount ip python3; do command -v "$task_tool" >/dev/null; done
[[ -d /etc/netns ]] || { printf '%s\n' '/etc/netns mount point is absent; no host directories will be created.' >&2; exit 1; }
TASK_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
mkdir -p "$TASK_ROOT/.cache"
TASK_RUN=$(mktemp -d "$TASK_ROOT/.cache/unified-linux.XXXXXXXX")
mkdir -p "$TASK_RUN/tmp" "$TASK_RUN/go-cache" "$TASK_RUN/evidence"
export TASK_ROOT TASK_RUN
TASK_HOST_NETNS=$(readlink /proc/self/ns/net)
export TASK_HOST_NETNS
git -C "$TASK_ROOT" rev-parse HEAD > "$TASK_RUN/evidence/source.txt"
git -C "$TASK_ROOT" status --porcelain >> "$TASK_RUN/evidence/source.txt"
printf 'Evidence: %s\n' "$TASK_RUN/evidence"
# Keep the host PID namespace visible: native safety checks compare against
# /proc/1/ns/net. A new PID namespace would make its PID 1 our test namespace.
unshare --user --map-root-user --mount --net bash -s -- "$@" <<'DUCKOS_ISOLATED'
set -euo pipefail
[[ $(readlink /proc/self/ns/net) != "$TASK_HOST_NETNS" ]] || exit 1
if TASK_INIT_NETNS=$(readlink /proc/1/ns/net 2>/dev/null); then
  [[ $(readlink /proc/self/ns/net) != "$TASK_INIT_NETNS" ]] || exit 1
fi
mount --make-rprivate /
mount -t tmpfs tmpfs /run
mount -t tmpfs tmpfs /etc/netns
mount --bind "$TASK_RUN/tmp" /tmp
mkdir -p /tmp/g
ip link set lo up
# Only disposable devices: UDP-send tests must have a route, with no path
# to a real LAN/WAN. External REALITY connectivity remains a separate gate.
ip link add ducktest0 type dummy
ip addr add 198.51.100.1/24 dev ducktest0
ip link set ducktest0 up
ip route add default dev ducktest0
cd "$TASK_ROOT"
export GOTOOLCHAIN=local GOPROXY=off GOCACHE="${DUCKOS_GO_CACHE:-$TASK_RUN/go-cache}" GOTMPDIR=/tmp/g TMPDIR=/tmp
# Native launcher tests demand readable host PID 1 namespace evidence, which
# is intentionally unavailable across a rootless user namespace. Their opt-ins
# stay unset; integration packet tests still create disposable nested netns.
unset DUCKOS_ISOLATED_NETNS_TEST DUCKOS_GUARD_REVIEW_NETNS
export DUCKOS_XRAY_STAGE=/tmp/xray-stage
if [[ -n ${DUCKOS_TEST_XRAY:-} ]]; then
  export XRAY_CENTER_XRAY_BIN="$DUCKOS_TEST_XRAY" XRAY_BIN="$DUCKOS_TEST_XRAY" DUCKOS_XRAY="$DUCKOS_TEST_XRAY"
fi
go version > "$TASK_RUN/evidence/environment.txt"
readlink /proc/self/ns/net >> "$TASK_RUN/evidence/environment.txt"
printf "parent namespace: %s\n" "$TASK_HOST_NETNS" >> "$TASK_RUN/evidence/environment.txt"
go mod verify > "$TASK_RUN/evidence/mod-verify.log" 2>&1
go vet ./... > "$TASK_RUN/evidence/vet.log" 2>&1
# CA-017: suite selection by explicit prerequisites. The rootless user
# namespace cannot provide the initial uid/gid + systemd witness three
# packages qualify; they are excluded from THIS contract with the
# exclusion recorded in the evidence (never a silent drop), and they
# stay mandatory under their own contracts — the installed Debian
# witness gate (and, where noted, the privileged runner). An
# environment that cannot hold a prerequisite reports it; it does not
# fake the witness.
cat > "$TASK_RUN/evidence/excluded-suites.txt" <<'DUCKOS_SCOPE'
# Rootless-contract exclusions (package: prerequisite -> owning gate):
# github.com/CrazyDuckLab/DuckOS/internal/qa
#   live dnsmasq + dhclient service witness; needs real uid/gid and
#   host binaries -> installed Debian witness gate.
# github.com/CrazyDuckLab/DuckOS/tests/layer_l
#   live lab qualification (veth pairs, transient systemd units, real
#   launcher sockets) -> installed Debian witness gate.
# github.com/CrazyDuckLab/DuckOS/internal/upnp/frontend
#   live NAT-PMP/PCP listener witness -> installed Debian witness gate
#   (the platform-neutral frontend tests still run in make check).
# Everything else in ./... runs HERE; skip reasons inside the jsonl
# evidence are per-test and explicit.
DUCKOS_SCOPE
# Packages with fixed namespace names share resources, so serialize them.
set +e
if [[ $# == 0 ]]; then
  mapfile -t ISOLATED_PKGS < <(go list ./... | grep -Ev '/(internal/qa|tests/layer_l|internal/upnp/frontend)$')
  set -- "${ISOLATED_PKGS[@]}"
fi
go test -race -json -count=1 -p=1 "$@" > "$TASK_RUN/evidence/go-race.jsonl" 2>&1
TASK_RESULT=$?
printf '%s\n' "$TASK_RESULT" > "$TASK_RUN/evidence/exit-code.txt"
exit "$TASK_RESULT"
DUCKOS_ISOLATED
