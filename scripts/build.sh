#!/usr/bin/env bash
set -euo pipefail
source "$(dirname -- "$0")/env.sh"
TARGET=${1:-amd64}
case "$TARGET" in amd64|arm64|armv7) TARGETS=("$TARGET");; all) TARGETS=(amd64 arm64 armv7);; *) printf '%s\n' 'Usage: bash scripts/build.sh [amd64|arm64|armv7|all]' >&2; exit 2;; esac
npm --prefix web run build
COMMIT=$(git rev-parse HEAD)
DIRTY=false
[[ -z $(git status --porcelain --untracked-files=normal) ]] || DIRTY=true
VERSION=$(bash "$(dirname -- "$0")/version.sh" "$COMMIT" "$DIRTY")
SOURCE_DATE_EPOCH=$(git show -s --format=%ct HEAD)
export SOURCE_DATE_EPOCH
mkdir -p dist
for ARCH in "${TARGETS[@]}"; do
  TASK_BUILD=$(mktemp -d "$ROOT/dist/.build-$ARCH.XXXXXXXX")
  trap 'if [[ -n ${TASK_BUILD:-} && -d "$TASK_BUILD" ]]; then rm -r -- "$TASK_BUILD"; fi' EXIT
  mkdir -p "$TASK_BUILD/bin" "$TASK_BUILD/web" "$TASK_BUILD/systemd"
  GOARCH=$ARCH
  [[ "$ARCH" != armv7 ]] || GOARCH=arm
  for PROGRAM in duck duck-api duck-agent duck-updater duck-restore duck-frr-launcher duck-wg-launcher duck-nft-launcher duck-route-launcher duck-tc-launcher duck-link-launcher; do
    CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" GOARM=7 go build -trimpath -buildvcs=false \
      -ldflags "-s -w -buildid= -X github.com/CrazyDuckLab/DuckOS/pkg/buildinfo.Version=$VERSION -X github.com/CrazyDuckLab/DuckOS/pkg/buildinfo.Commit=$COMMIT" \
      -o "$TASK_BUILD/bin/$PROGRAM" "./cmd/$PROGRAM"
  done
  cp -R web/dist/. "$TASK_BUILD/web/"
  # Strip macOS Finder / AppleDouble metadata from the web bundle so the
  # installer's manifest check does not include them in SHA256SUMS.
  find "$TASK_BUILD/web" -name '.DS_Store' -delete -o -name '._*' -delete
  cp packaging/systemd/*.service "$TASK_BUILD/systemd/"
  # The source templates default to test. Change only the staged copies in
  # stable releases, before their contents are bound to the manifest.
  if [[ $VERSION == v* && $VERSION != *-* ]]; then
    for service in duck-agent duck-api; do
      unit="$TASK_BUILD/systemd/$service.service"
      sed '/^ExecStart=/s/--environment test/--environment production/' "$unit" > "$unit.new"
      grep -Eq '^ExecStart=.* --environment production( |$)' "$unit.new" || {
        printf 'Missing production environment in %s\n' "$service" >&2
        exit 1
      }
      mv "$unit.new" "$unit"
    done
  fi
  cp scripts/install.sh "$TASK_BUILD/install.sh"
  cp LICENSE COPYRIGHT.md "$TASK_BUILD/"
  # Strip macOS Finder / AppleDouble metadata from the systemd unit files
  # so a later tar on Darwin does not carry ._* sidecar files that the
  # installer's manifest check would treat as unlisted artifact entries.
  find "$TASK_BUILD/systemd" -name '._*' -delete -o -name '.DS_Store' -delete
  # Vendor an integrity-pinned xray-core binary into the artifact.
  # Fails the build if the upstream zip digest, the extracted-ELF
  # installer pin or the mandatory license staging cannot be
  # verified.
  bash "$ROOT/scripts/stage_xray.sh" "$TASK_BUILD"
  printf '%s\n' "$VERSION" > "$TASK_BUILD/VERSION"
  GO_LIVE=$(go env GOVERSION)
  node scripts/manifest.mjs "$TASK_BUILD" "$VERSION" "$COMMIT" "$DIRTY" "$ARCH" "$SOURCE_DATE_EPOCH" "$GO_LIVE"
  # CA-003: the integrity manifest is part of the build contract. The
  # producer verifies the complete payload against SHA256SUMS before
  # the artifact is published to dist — a mismatching build never
  # ships, and the installer's fail-closed verifier always has a
  # manifest worth checking.
  (
    cd "$TASK_BUILD" &&
      if command -v sha256sum >/dev/null 2>&1; then
        sha256sum -c --quiet SHA256SUMS
      else
        shasum -a 256 -c SHA256SUMS >/dev/null
      fi
  ) || { printf '%s\n' 'SHA256SUMS verification failed; refusing to publish the artifact.' >&2; exit 1; }
  # Replace only this repository-generated artifact, preserving prior output for review.
  DEST="$ROOT/dist/duckos-linux-$ARCH"
  if [[ -e "$DEST" ]]; then
    [[ -d "$DEST" && ! -L "$DEST" && -f "$DEST/BUILD-INFO.json" ]] || { printf '%s\n' 'Unexpected dist destination; refusing replacement.' >&2; exit 1; }
    OLD=$(mktemp -d "$ROOT/dist/.previous-$ARCH.XXXXXXXX")
    mv "$DEST" "$OLD/payload"
    printf 'Previous local build preserved: %s\n' "$OLD/payload"
  fi
  mv "$TASK_BUILD" "$DEST"
  TASK_BUILD=
  printf 'Built %s (%s; cross-compiled on %s/%s)\n' "$DEST" "$VERSION" "$(uname -s)" "$(uname -m)"
done
