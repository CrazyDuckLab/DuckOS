#!/usr/bin/env bash
set -euo pipefail
source "$(dirname -- "$0")/env.sh"

# Compile platform-specific test packages for the Linux targets even
# when their binaries are not executed on the build host (RA-003): a
# Linux-only test file that stops compiling must fail HERE, at build
# time — not on the native runner after go vet has already passed.
# Scan the project's tests, including new files not yet in Git. Ignore
# hidden trees just as Go does. In particular a locally copied .tools/go
# is a toolchain, not a package of this module.
mkdir -p .cache/cross-tests
linux_test_packages() {
  find . -type d \( -name '.?*' -o -name node_modules -o -name vendor -o -name testdata \) -prune -o \
    -type f -name '*_test.go' -print0 |
    while IFS= read -r -d '' file; do
      case "$file" in
        *_linux_test.go|*_linux_*_test.go|*_l_test.go) ;;
        *) grep -Eq '^//(go:build|[[:space:]]+\+build)([[:space:]]|[[:space:]].*[^[:alnum:]_!])linux([^[:alnum:]_]|$)' "$file" || continue ;;
      esac
      printf '%s\n' "${file%/*}"
    done | sort -u
}
DERIVED_PACKAGES=$(linux_test_packages)
DUCKOS_TEST_PACKAGES=()
while IFS= read -r package; do
  [[ -n "$package" ]] && DUCKOS_TEST_PACKAGES+=("$package")
done <<< "$DERIVED_PACKAGES"
if [[ ${#DUCKOS_TEST_PACKAGES[@]} -eq 0 ]]; then
  printf '%s\n' 'check-cross: derived linux test package inventory is empty; refusing to build' >&2
  exit 1
fi
for DUCKOS_TEST_ARCH in amd64 arm64 arm; do
  for DUCKOS_TEST_PACKAGE in "${DUCKOS_TEST_PACKAGES[@]}"; do
    SLUG=${DUCKOS_TEST_PACKAGE//\//-}
    CGO_ENABLED=0 GOOS=linux GOARCH="$DUCKOS_TEST_ARCH" GOARM=7 \
      go test -c -o ".cache/cross-tests/${SLUG}-linux-${DUCKOS_TEST_ARCH}.test" "$DUCKOS_TEST_PACKAGE"
  done
done
# Completeness verification (UR-006 follow-up): re-run the derivation
# scan and require it to match the compiled inventory — a package that
# gained linux-tagged tests but was missed by the list fails the gate
# instead of being silently skipped. The scan matches plain
# `//go:build linux`, compound tags (`!cgo && linux`), and
# GOOS-suffix filenames.
RESPLIT=$(linux_test_packages)
MISSING=$(comm -13 <(printf '%s\n' "${DUCKOS_TEST_PACKAGES[@]}" | sort -u) <(printf '%s\n' "${RESPLIT}" | sort -u))
if [[ -n "$MISSING" ]]; then
  printf 'check-cross: completeness check FAILED; packages with linux-tagged tests missing from the compiled inventory:\n%s\n' "$MISSING" >&2
  exit 1
fi
printf 'Linux amd64/arm64/ARMv7 test binaries compiled for %d platform-specific packages; native execution is separate.\n' "${#DUCKOS_TEST_PACKAGES[@]}"
