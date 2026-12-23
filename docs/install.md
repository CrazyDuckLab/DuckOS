# Install DuckOS 1.0.4 on Debian 13

[Установка на русском](user/quick-start-ru.md) · [First login](user/getting-started.md) · [Existing installation](user/updates-and-rollback.md)

Start with a fresh Debian 13 machine running systemd. Keep a console open in case you lose SSH. DuckOS installs packages, enables systemd-networkd and takes over startup for FRR and WireGuard. Use a separate machine if this one already handles routing or VPN connections.

Run `ip -br link` first. If you see only `lo`, attach a network adapter and repeat the check. DuckOS needs at least one interface with a unique unicast MAC address. The name must start with a lowercase letter and contain only lowercase letters, digits and hyphens (15 characters at most). Names starting with `ducklab-` are reserved for tests. You can run `get.sh --download` without an adapter if you already have a way to reach GitHub.

## Install from GitHub

You need curl, CA certificates and a root shell or sudo. The command below runs [get.sh](https://github.com/CrazyDuckLab/DuckOS/blob/main/get.sh) as root. If you prefer to review it first, download it to a new directory and read it before running `sudo bash get.sh`.

```bash
curl -fsSL https://raw.githubusercontent.com/CrazyDuckLab/DuckOS/main/get.sh | sudo bash
```

Check the hostname and type `yes`. The script selects the package, checks its SHA-256 against the value in the script, installs dependencies with APT and runs the package’s own preflight. It stops if it finds an existing installation. APT may already have installed packages if a later check fails.

When the installer finishes successfully, [open the dashboard](#dashboard-and-enrollment). You still need to assign the LAN and WAN ports. For an existing installation, see [updates and rollback](user/updates-and-rollback.md).

For this exact version, use the [1.0.4 installer](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/get.sh) from the release. The archive checksums are added after the source tag is built. The bootstrap script in the source snapshot still points to the preceding release.

### Other ways to run get.sh

If you saved the script locally, choose **one** of these commands.

| Command | What it does |
| --- | --- |
| `bash get.sh --download` | Save the verified archive in the current directory without installing anything. Existing files are left alone. |
| `sudo bash get.sh --check` | Download and run the host checks without installing packages. Install the prerequisites below first. |
| `sudo bash get.sh --yes` | Install on a fresh machine without a prompt. All host and archive checks still run. |

## Manual installation

Check the kernel and Debian architecture on the target machine.

```bash
uname -m
dpkg --print-architecture
```

| Kernel architecture | Debian architecture | Artifact suffix |
|---|---|---|
| `x86_64` | `amd64` | `amd64` |
| `aarch64` / `arm64` | `arm64` | `arm64` |
| `armv7l`, `armv8l` or `aarch64` | `armhf` | `armv7` |

ARMv7 is a 32-bit ARM build using `GOARCH=arm GOARM=7`.
See the [platform matrix](compatibility.md) for the test environments.

Run the following commands in a new directory. Change `amd64` to `arm64` or `armv7` if needed.

```bash
ARCH=amd64
ARCHIVE="duckos-v1.0.4-linux-${ARCH}.tar.gz"
BASE=https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4
curl --fail --location --output "$ARCHIVE" "$BASE/$ARCHIVE"
curl --fail --location --output SHA256SUMS "$BASE/SHA256SUMS"
grep -F "  $ARCHIVE" SHA256SUMS | sha256sum --check -
```

Continue only if the selected filename appears next to `OK`. A checksum detects damaged files. You still need to trust the GitHub source of the checksum and archive.

## Prerequisites and root-owned staging

On a fresh system, install the tools the installer needs, including Python for ELF verification and `libcap2-bin` for service permissions.

```bash
sudo apt-get update
sudo apt-get install iproute2 nftables curl ca-certificates passwd coreutils findutils python3 wireguard-tools frr libcap2-bin dnsmasq-base
```

Use a separate administrator account. DuckOS reserves `duckos`, `duckos-agent` and `duck-dnsmasq` for services. Unpack only one architecture at a time. Stop if either staging directory already exists.

```bash
mkdir duckos-v1-download
tar -xzf "$ARCHIVE" -C duckos-v1-download
bash duckos-v1-download/duckos-v1.0.4/install.sh \
  --artifact "$(pwd -P)/duckos-v1-download/duckos-v1.0.4" --verify-artifact
sudo mkdir -m 0700 /root/duckos-install
sudo cp -R duckos-v1-download/duckos-v1.0.4 /root/duckos-install/
sudo chown -hR root:root /root/duckos-install/duckos-v1.0.4
sudo chmod -R go-w /root/duckos-install/duckos-v1.0.4
```

Run the install step from the root-owned copy. The installer refuses a path if a non-root user owns it or can write to it.

## Preflight and install

```bash
sudo bash /root/duckos-install/duckos-v1.0.4/install.sh \
  --artifact /root/duckos-install/duckos-v1.0.4 --check
sudo bash /root/duckos-install/duckos-v1.0.4/install.sh \
  --artifact /root/duckos-install/duckos-v1.0.4
sudo systemctl status duck-agent duck-api duck-frr-launcher duck-wg-launcher duck-nft-launcher duck-route-launcher duck-tc-launcher duck-link-launcher --no-pager
curl --fail http://127.0.0.1:8080/api/v1/health
cat /opt/duckos/current/VERSION
```

The installer checks `/api/v1/ready` and `/api/v1/overview` with authentication. A response from `/api/v1/health` alone only tells you the API is running.
Use an enrolled session for API checks after Owner enrollment. Do not expose
credentials in command arguments or logs.

Check `/opt/duckos/current/BUILD-INFO.json` for the commit, architecture, `v1.0.4` and `dirty=false`.
`/run/duckos-agent` must be `root:duckos 0750`. The Agent runs as UID 0 with zero effective
Linux capabilities. The nft and WireGuard launchers are limited to `CAP_NET_ADMIN`.
Native `frr.service` and `wg-quick@.service` are masked to avoid competing owners.

## Dashboard and enrollment

On your computer, replace `user@192.0.2.10` with your SSH login and the router address. Keep the terminal open.

```bash
ssh -N -L 8080:127.0.0.1:8080 user@192.0.2.10
```

Open `http://127.0.0.1:8080`. Read `/etc/duckos/api-token` privately on the host
when the first-run enrollment screen requires it. Create an Owner with a strong
unique passphrase; do not paste the credential into issues, chats or logs.
Follow [getting started](user/getting-started.md).
There is no automatic mDNS discovery or browser-trusted LAN TLS onboarding.

## CLI availability

The CLI is available at `/opt/duckos/current/bin/duck`. Run it with its full path or add the directory to your PATH. See [CLI and API](cli-api.md).

## Failure and recovery

Check the installation status and the last 100 log entries.

```bash
sudo cat /var/lib/duckos/install-status
sudo journalctl -u duck-agent -u duck-api -u duck-frr-launcher -u duck-wg-launcher -u duck-nft-launcher -u duck-route-launcher -u duck-tc-launcher -u duck-link-launcher --no-pager -n 100
```

Do not delete installation paths or identities to make preflight pass.
An interrupted install requires an explicit recovery decision.
See [troubleshooting](troubleshooting.md) and [recovery](user/recovery.md).
For an existing installation, use the [signed `.duck` packages](user/updates-and-rollback.md). The first time you enable updates, you need a package matching the version and architecture already on the machine.

## Build from source

Use a clean checkout of the intended commit, then `make bootstrap`, `make deps`, `make check` and
`make build-all`. For an official release, create a local tag on the frozen clean source commit
and set `DUCKOS_RELEASE_VERSION=v1.0.4` before invoking the builder.
Do not move an existing tag. Without that variable, builds use an internal
development identifier. The official builder produces `dist/duckos-linux-amd64`,
`dist/duckos-linux-arm64` and `dist/duckos-linux-armv7`. Verify each with its
supplied `install.sh --artifact <absolute-directory> --verify-artifact`.
Dirty builds are refused for target installation.
