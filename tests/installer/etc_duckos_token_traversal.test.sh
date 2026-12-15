#!/usr/bin/env bash
# Regression test (reaccept-9879dae installed witness) — the DuckOS
# installer MUST provision /etc/duckos with group-traversable
# ownership (root:duckos 0750) because duck-api (system user `duckos`,
# no DAC override) reads /etc/duckos/api-token (root:duckos 0640).
#
# Failure mode (now-fixed): a later `install -d ... /etc/duckos` line
# in the wifi/cellular block recreated the directory root-only (0700
# root:root), silently revoking traversal. On a fresh install duck-api
# then crash-looped with "API token file cannot be read" and the
# installer's authenticated readiness deadline aborted the install.
#
# The test extracts every `install -d` line of the real install.sh that
# mentions /etc/duckos and executes them against a mock install(1) that
# records owner/group/mode, so it runs on any host. Exit 0 = pass.
set -euo pipefail

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

LOG="$TMP/install.log"
ETC_OUT="$TMP/etc-out.txt"
> "$LOG"
> "$ETC_OUT"

MOCK_INSTALL="$TMP/mockbin"
mkdir -p "$MOCK_INSTALL"
cat > "$MOCK_INSTALL/install" <<'EOF'
#!/usr/bin/env bash
DUMMY_INSTALL_LOG="${DUMMY_INSTALL_LOG:-/dev/null}"
ETC_OUT="${ETC_OUT:-/dev/null}"
printf '%s\n' "$*" >> "$DUMMY_INSTALL_LOG"
if [[ "${1:-}" == "-d" ]]; then
  shift
  OWNER=""; GROUP=""; MODE=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      -o) OWNER="$2"; shift 2 ;;
      -g) GROUP="$2"; shift 2 ;;
      -m) MODE="$2"; shift 2 ;;
      --) shift; break ;;
      -*) shift ;;
      *)
        if [[ "$1" == */etc/duckos || "$1" == "/etc/duckos" ]]; then
          printf '/etc/duckos owner=%s group=%s mode=%s\n' "${OWNER:-?}" "${GROUP:-?}" "${MODE:-?}" >> "$ETC_OUT"
        fi
        shift ;;
    esac
  done
fi
exit 0
EOF
chmod 0755 "$MOCK_INSTALL/install"

export PATH="$MOCK_INSTALL:$PATH"
export DUMMY_INSTALL_LOG="$LOG"
export ETC_OUT="$ETC_OUT"

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")"/.. && pwd)"
INSTALLER="$SCRIPT_DIR/../scripts/install.sh"

# Execute every install -d line of the real installer that touches
# /etc/duckos so a reintroduced conflicting creation fails here.
LINES=$(grep -n "install -d" "$INSTALLER" | grep '/etc/duckos' | cut -d: -f1 || true)
if [[ -z "$LINES" ]]; then
  printf 'FAIL: install.sh no longer provisions /etc/duckos with install -d\n' >&2
  exit 1
fi
while IFS= read -r LINE; do
  sed -n "${LINE}p" "$INSTALLER" | bash
done <<< "$LINES"

if [[ ! -s "$ETC_OUT" ]]; then
  printf 'FAIL: no /etc/duckos provisioning recorded\n' >&2
  cat "$LOG" >&2
  exit 1
fi

while IFS= read -r ENTRY; do
  echo "Provisioned: $ENTRY"
  OWNER=$(echo "$ENTRY" | sed -n 's/.*owner=\([^ ]*\).*/\1/p')
  GROUP=$(echo "$ENTRY" | sed -n 's/.*group=\([^ ]*\).*/\1/p')
  MODE=$(echo "$ENTRY" | sed -n 's/.*mode=\([^ ]*\).*/\1/p')
  if [[ "$OWNER" != "root" || "$GROUP" != "duckos" || "$MODE" != "0750" ]]; then
    printf 'FAIL: /etc/duckos provisioned as owner=%s group=%s mode=%s — duck-api must be able to traverse to api-token (want root:duckos 0750)\n' "$OWNER" "$GROUP" "$MODE" >&2
    exit 1
  fi
done < "$ETC_OUT"

printf 'PASS: every /etc/duckos provisioning keeps root:duckos 0750\n'
