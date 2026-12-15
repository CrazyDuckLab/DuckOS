#!/usr/bin/env bash
# DuckOS installer for a fresh Debian 13 host. Download and review this file
# before running it as root if you prefer the manual installation path.
set -euo pipefail

fail() { printf 'DuckOS: %s\n' "$*" >&2; exit 1; }

select_package() {
  case "$1/$2" in
    amd64/x86_64)
      arch=amd64
      digest=268badfdc49a42c1876431709e120f45f44e9ee420ac5670ce73f229ebbb4879 ;;
    arm64/aarch64|arm64/arm64)
      arch=arm64
      digest=3d0bac8c5fa447cc932e08f66b824b234739c93aa3b3565de1ce0120988a4ba0 ;;
    armhf/armv7l|armhf/armv8l|armhf/aarch64)
      arch=armv7
      digest=3de8e52bcce3da108b50b7ecef8c4ae811a3469732562000411d8cfb5c906bd9 ;;
    *) fail "Unsupported Debian architecture and kernel ($1/$2)." ;;
  esac
}

fresh_host() {
  local p
  [[ $EUID -eq 0 ]] || fail 'Run as root or use sudo.'
  [[ -d /run/systemd/system && $(< /proc/1/comm) == systemd ]] || fail 'Boot Debian 13 with systemd before installing.'
  for p in /opt/duckos /etc/duckos /var/lib/duckos /var/lib/duckos-* /usr/libexec/duckos /etc/duckos-dnsmasq /run/duckos-* /etc/systemd/system/duck-*.service* /usr/lib/systemd/system/duck-*.service*; do
    [[ ! -e "$p" && ! -L "$p" ]] || fail "Found $p. This installer is for a fresh host only. See the recovery guide."
  done
  for p in duckos duckos-agent duck-dnsmasq; do
    if getent passwd "$p" >/dev/null || getent group "$p" >/dev/null; then
      fail "User or group $p already exists. Use a fresh Debian host."
    fi
  done
  if command -v ss >/dev/null && [[ -n $(ss -H -ltn 'sport = :8080') ]]; then
    fail 'TCP port 8080 is already in use.'
  fi
  if systemctl is-active --quiet frr.service || systemctl list-units --state=active --no-legend 'wg-quick@*.service' | grep -q wg-quick; then
    fail 'Found an active FRR or wg-quick service. Use a fresh Debian host.'
  fi
  [[ -d /root && ! -L /root && $(stat -c %u /root) == 0 ]] || fail 'Expected a root-owned /root directory.'
  (( (8#$(stat -c %a /root) & 0022) == 0 )) || fail '/root must not be writable by group or others.'
}

# v1.0.0 enables the route, tc and link launchers for the next boot.
# Bring them up now. The other launchers may still be starting when
# the API first responds, so check both service state and the sockets.
finish_services() {
  local unit socket pending deadline=$((SECONDS + 90))
  systemctl start duck-route-launcher.service duck-tc-launcher.service duck-link-launcher.service
  while :; do
    pending=
    for unit in duck-api duck-agent duck-frr-launcher duck-wg-launcher duck-nft-launcher duck-route-launcher duck-tc-launcher duck-link-launcher; do
      systemctl is-active --quiet "$unit.service" || pending="$pending $unit"
    done
    for socket in frr-launcher wg-launcher nft-launcher route-launcher tc-launcher brport-launcher; do
      [[ -S /run/duckos-agent/$socket.sock ]] || pending="$pending $socket.sock"
    done
    if [[ -z "$pending" ]]; then
      printf '%s\n' 'DuckOS is ready. All eight services are active.'
      return
    fi
    (( SECONDS < deadline )) || fail "Installed, but still waiting for:$pending. Check systemctl and the journal before configuring the network."
    sleep 1
  done
}

main() {
  local mode=${1:-install} answer arch digest file artifact
  local version=v1.0.0 base=https://github.com/CrazyDuckLab/DuckOS/releases/download
  case "$mode" in
    --help|-h) echo 'Usage: bash get.sh [--check | --download | --yes]'; return ;;
    --check|--download|--yes|install) ;;
    *) fail 'Unknown option. Use --help.' ;;
  esac
  (( $# <= 1 )) || fail 'Choose one option.'
  export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C
  unset TAR_OPTIONS
  umask 022
  [[ $(uname -s) == Linux && -r /etc/os-release ]] || fail 'DuckOS requires Debian 13.'
  grep -Eq '^ID="?debian"?$' /etc/os-release && grep -Eq '^VERSION_ID="?13"?$' /etc/os-release || fail 'DuckOS requires Debian 13.'
  select_package "$(dpkg --print-architecture)" "$(uname -m)"
  file="duckos-$version-linux-$arch.tar.gz"
  command -v curl >/dev/null || fail 'Install curl and ca-certificates first.'
  if [[ $mode == --download ]]; then
    [[ ! -e "$PWD/$file" && ! -L "$PWD/$file" ]] || fail "$file already exists. Choose an empty directory."
    work=$(mktemp -d "$PWD/.duckos.XXXXXXXX")
  else
    fresh_host
    if [[ $mode == install ]]; then
      printf '%s\n' "Install DuckOS $version ($arch) on $(hostname)?" \
        'Use a fresh host with console access. DuckOS installs Debian packages,' \
        'enables networkd and takes over FRR and wg-quick startup.'
      printf 'Type yes to continue: '
      read -r answer </dev/tty && [[ $answer == yes ]] || fail 'Cancelled before installation.'
    fi
    work=$(mktemp -d /root/duckos-install.XXXXXXXX)
  fi
  trap 'rm -rf -- "$work"' EXIT
  trap 'exit 1' HUP INT TERM
  printf 'Downloading %s\n' "$file"
  curl -q --proto '=https' --proto-redir '=https' --fail --silent --show-error --location \
    --connect-timeout 20 --max-time 600 --retry 2 -o "$work/$file" "$base/$version/$file"
  (cd "$work" && printf '%s  %s\n' "$digest" "$file" | sha256sum --check -) || fail 'Archive verification failed.'
  if [[ $mode == --download ]]; then
    ln -T -- "$work/$file" "$PWD/$file"
    printf 'Saved %s\n' "$PWD/$file"
    return
  fi
  tar -xzf "$work/$file" --no-same-owner -C "$work"
  artifact="$work/duckos-$version"
  if [[ $mode != --check ]]; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get update
    apt-get install -y --no-install-recommends --no-remove iproute2 nftables curl ca-certificates passwd \
      coreutils findutils python3 libcap2-bin dnsmasq-base wireguard-tools frr
  fi
  bash "$artifact/install.sh" --artifact "$artifact" --check
  if [[ $mode == --check ]]; then return; fi
  bash "$artifact/install.sh" --artifact "$artifact"
  finish_services
  printf '%s\n' 'Next, run this on your computer with the SSH login and address of this router:' \
    '  ssh -N -L 8080:127.0.0.1:8080 user@router-ip' \
    'Open http://127.0.0.1:8080 and create the Owner account.'
}

# Only start after Bash has parsed the complete installer. Keep stdin separate
# from the script stream, including when a package manager runs.
main "$@" </dev/null
