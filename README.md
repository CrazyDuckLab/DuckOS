<p align="center"><img src="docs/assets/presentation/hero.svg" width="1120" alt="DuckOS — your network, your rules."></p>

<h1 align="center">DuckOS</h1>
<p align="center"><strong>Inspect your network. Apply a change. Keep a way back.</strong><br>A self-hosted Debian control plane for networking, tunnels and diagnostics.</p>
<p align="center"><a href="#quick-start"><strong>Try beta.4</strong></a> · <a href="#what-ships">What ships</a> · <a href="#the-interface">Interface</a> · <a href="https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/README.md">Release documentation</a> · <a href="#по-русски">По-русски</a></p>

**Current published release: [v0.1.0-beta.4 — Xray Center](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v0.1.0-beta.4).** This is a prerelease for an isolated Debian 13 evaluation host with console access. It is not a production-qualified router replacement.

## Why try it?

DuckOS puts network configuration, access and recovery in one local interface. It is aimed at Linux network operators and homelab builders who want to inspect a proposed change, apply it with confirmation and understand what the system actually observed.

- **Changes with a recovery path.** Safe Apply validates a candidate, preserves the previous state and requires confirmation. Missing confirmation triggers rollback; a failed rollback stays visible.
- **Tunnels in the same control plane.** WireGuard and Xray Center sit alongside networking and diagnostics, with an authenticated API and scoped privileged operations.
- **Visible evidence.** Reachable API, configured state and verified behavior are distinct. Missing observations are shown as missing.
- **Local operation.** No mandatory cloud account. Easy and Full modes use the same configuration model; the UI supports EN, RU, DE and ES.

**Best first use:** a disposable Debian VM or separate lab host. If you need a supported drop-in home router, arbitrary consumer-router firmware or a public OTA channel today, this beta does not provide that.

## What ships

| Area | Published beta.4 scope |
|---|---|
| Xray Center | Authenticated server, client, subscription and node management; durable identity revocation and catalog changes |
| Router Core | WireGuard servers/peers, Xray VLESS/TLS and REALITY, FRR/BGP integration and scoped launchers |
| Configuration & recovery | Safe Apply, a durable journal, management protection and boot recovery |
| Operator access | Owner enrollment, sessions, RBAC, protected secret storage, Web UI and authenticated API |
| Diagnostics | Doctor, observed state, bounded Speed Lab probes and Wake-on-LAN |

The standalone `duck` CLI is **built separately from source**; the public installer archive does not install it. UPnP/NAT-PMP/PCP frontends, broader hardware support and future UI work must not be inferred from this table.

[Beta.4 verification and limitations](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v0.1.0-beta.4) · [Compatibility](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/compatibility.md) · [Full limitations](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/beta-limitations.md)

## Quick start

**Prepare:** fresh Debian 13 with systemd, administrator access, an isolated network, a recovery snapshot and an out-of-band console. The archive installer refuses an existing installation. Keep your management interface outside network changes.

1. **Choose the release archive** for `amd64`, `arm64` or `armv7`; check both `uname -m` and `dpkg --print-architecture`.
2. **Verify the download**, install prerequisites and stage the extracted payload under root-owned directories using the [beta.4 installation guide](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/install.md).
3. **Run preflight before installation**, then complete Owner enrollment through the local management listener.
4. **Verify one small workflow** on the lab network before adding tunnels or routing changes. Check the observed result and recovery behavior, not just the API status.

Download example for AMD64:

```bash
ARCH=amd64
ARCHIVE="duckos-v0.1.0-beta.4-linux-${ARCH}.tar.gz"
BASE=https://github.com/CrazyDuckLab/DuckOS/releases/download/v0.1.0-beta.4
curl --fail --location --output "$ARCHIVE" "$BASE/$ARCHIVE"
curl --fail --location --output SHA256SUMS "$BASE/SHA256SUMS"
sha256sum --check --ignore-missing SHA256SUMS
```

Require an **OK** result for your archive. Checksums detect corruption; trust in the publisher still depends on the release source. These commands only download and verify; continue with the guide's prerequisite, staging and preflight steps.

After installation, forward the management listener from your workstation. Replace the example login and TEST-NET address with your lab host:

```bash
ssh -N -L 8080:127.0.0.1:8080 user@192.0.2.10
```

Open `http://127.0.0.1:8080` and follow [Owner enrollment](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/user/getting-started.md). Read the bootstrap credential privately on the host.

**Already installed?** Public `.tar.gz` assets are fresh-install payloads, not signed `.duck` updates. Do not delete an existing installation to bypass preflight. The operator update path requires trusted keys, an independent supervisor and a signed baseline; see the [update contract](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/update-system.md).

## The interface

Easy Mode provides an overview; Full Mode exposes more detail. These are **historical beta.1 screenshots**, retained to illustrate the interface. They are not a beta.4 demonstration or proof of its feature coverage.

![Historical DuckOS beta.1 Easy Mode](docs/assets/screenshots/01-easy-home.png)

<details>
<summary>Historical Full Mode / System Overview</summary>

![Historical DuckOS beta.1 System Overview](docs/assets/screenshots/02-system-overview.png)

[Capture provenance](docs/assets/screenshots/README.md). “Status incomplete” means evidence is missing; API reachability alone does not establish health.

</details>

## What has been checked?

| Platform / check | Evidence recorded for the published release |
|---|---|
| Debian 13 AMD64 under software-emulated QEMU | Exact-source fresh installation, authenticated readiness, service restart, VM reboot and the documented signed update/rollback path |
| Native Linux AMD64 | Isolated networking and pinned Xray runtime tests, including VLESS/REALITY traffic |
| AMD64, ARM64 and ARMv7 artifacts | Builds, manifests, ELF/installer verification, pinned component hashes and checksums |
| Physical ARM hardware, power loss, general migrations and production capacity | Not qualified by this release |

Laboratory signing used ephemeral test trust. No official production signing key, signed public `.duck` asset or public OTA service is supplied. [Read the full release record](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v0.1.0-beta.4).

## Source and documentation

**The published beta.4 source is the [v0.1.0-beta.4 tag](https://github.com/CrazyDuckLab/DuckOS/tree/v0.1.0-beta.4).** The `main` branch retains an earlier code/documentation baseline. Use the tagged source and the version-matched links below when evaluating beta.4; do not mix the old beta.2 installation examples with newer archives.

[Install](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/install.md) · [Architecture](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/architecture.md) · [Safe Apply](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/user/safe-apply.md) · [Recovery](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/user/recovery.md) · [Development](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/development.md)

[Report an installation problem](https://github.com/CrazyDuckLab/DuckOS/issues/new/choose) with your release, architecture and failing step. Documentation feedback and lab reports are welcome. External code contributions remain subject to the existing [contribution policy](CONTRIBUTING.md) and draft CLA; this page does not change those terms.

## По-русски

**DuckOS — платформа управления сетью на Debian.** В одном интерфейсе: сетевые настройки, WireGuard, Xray Center, диагностика и применение изменений с подтверждением и откатом. Для обычной работы не нужен облачный аккаунт.

Текущий опубликованный выпуск — **beta.4**. Начните с отдельной Debian 13 VM, снимка и доступа к консоли. Это тестовый выпуск, а не готовая замена основного роутера. ARM64/ARMv7 прошли сборку и проверку артефактов; аппаратная установка на ARM не заявлена проверенной.

[Скачать beta.4 и прочитать русские заметки](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v0.1.0-beta.4) · [Установка именно beta.4](https://github.com/CrazyDuckLab/DuckOS/blob/v0.1.0-beta.4/docs/install.md) · [Сообщить о проблеме](https://github.com/CrazyDuckLab/DuckOS/issues/new/choose)

---

[GPL-3.0-only](LICENSE) · [Security](SECURITY.md) · [Trademark policy](TRADEMARKS.md) · Maintained by [Viacheslav Fomenko](https://github.com/viacheslav-fomenko).

