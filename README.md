<p align="center">
  <img src="docs/assets/presentation/duckos-v1.png" width="100%" alt="DuckOS v1.0.0 — Your network. Your call. Self-hosted on Debian 13.">
</p>

<h1 align="center">One place to run your network</h1>
<p align="center">Turn a Debian 13 host into a router you control. Manage LANs, VPNs and routing from a local web panel, with a way back when a change cuts the connection.</p>

<p align="center">
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.0/duckos-v1.0.0-linux-amd64.tar.gz"><img src="docs/assets/presentation/amd64.svg" width="29%" alt="Download AMD64"></a>
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.0/duckos-v1.0.0-linux-arm64.tar.gz"><img src="docs/assets/presentation/arm64.svg" width="29%" alt="Download ARM64"></a>
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.0/duckos-v1.0.0-linux-armv7.tar.gz"><img src="docs/assets/presentation/armv7.svg" width="29%" alt="Download ARMv7"></a>
</p>
<p align="center">
  <a href="docs/install.md"><b>Install</b></a> &nbsp;·&nbsp;
  <a href="docs/user/README.md">User guide</a> &nbsp;·&nbsp;
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.0">Release notes &amp; checksums</a> &nbsp;·&nbsp;
  <a href="docs/user/quick-start-ru.md">На русском</a>
</p>

## From a port to a tunnel

See the state of your interfaces, connect two sites with WireGuard, then check whether the clients on each side can actually reach each other. The panel, API and CLI run on your hardware. No cloud account is required.

[![DuckOS Full mode, showing a WAN, LAN, two VLANs, WireGuard and VXLAN](docs/assets/screenshots/interfaces.png)](docs/assets/screenshots/interfaces.png)

| You want to… | Start here |
| --- | --- |
| Split a local network | [LAN and VLAN](docs/user/lan-vlan.md) · Interfaces, addresses, DHCP and DNS |
| Connect two sites | [VPN](docs/user/wireguard.md) · WireGuard peers, Xray and external tunnel status |
| Choose a path for traffic | [Routing](docs/user/routing.md) · Multi-WAN, policy routes and FRR |
| Control bandwidth | [Full mode](docs/user/full-mode.md) · QoS plan preview, confirmation and rollback |
| Find out what changed | [Diagnostics](docs/user/doctor-and-diagnostics.md) · Observations, checks and recovery |

## Simple when you want it. Detailed when you need it.

<table>
<tr><td width="50%"><a href="docs/assets/screenshots/devices.png"><img alt="Easy mode device list" src="docs/assets/screenshots/devices.png"></a></td><td width="50%"><a href="docs/assets/screenshots/search.png"><img alt="Search results for WireGuard" src="docs/assets/screenshots/search.png"></a></td></tr>
<tr><td><b>Easy mode</b><br>Check addresses and link states at a glance.</td><td><b>Jump to a setting</b><br>Press <kbd>Ctrl</kbd> + <kbd>K</kbd> or <kbd>⌘</kbd> + <kbd>K</kbd> and type a name.</td></tr>
</table>

The panel supports English, Russian, German and Spanish. [Open the gallery](docs/assets/screenshots/README.md) for compact navigation, dark mode and the phone layout. Screens above use the current web build with example network data.

## Make a change. Keep a way back.

For a **Safe Apply** operation, review the proposed change and apply it with a confirmation window. Check connectivity from a second session. Confirm when the intended path works, or choose rollback. If the window expires, the service attempts to restore the prior configuration. Reopen the panel to check the recorded outcome.

[How Safe Apply works](docs/user/safe-apply.md) · [Recovery guide](docs/user/recovery.md)

## Get started

Use a fresh **Debian 13** host with systemd and console access. Select the architecture matching the host. The following example downloads and checks the AMD64 package.

```bash
ARCH=amd64
BASE=https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.0
FILE="duckos-v1.0.0-linux-${ARCH}.tar.gz"
curl -fLO "$BASE/$FILE"
curl -fLO "$BASE/SHA256SUMS"
grep -F "  $FILE" SHA256SUMS | sha256sum --check -
```

Check for an **OK** result, then follow the [installation and preflight guide](docs/install.md). These archives are for fresh installs. Use the [update guide](docs/user/updates-and-rollback.md) for an existing system.

After setup, forward the local dashboard to your workstation. Replace the sample login and address with your own.

```bash
ssh -N -L 8080:127.0.0.1:8080 user@192.0.2.10
```

Open [the dashboard](http://127.0.0.1:8080) and [enroll the first owner](docs/user/getting-started.md).

## Tested paths

- **AMD64** · Two Debian 13 virtual machines, client traffic over WireGuard, BGP peering and VXLAN.
- **802.1Q** · Two isolated DuckOS instances on one Linux host. VLAN 10 and 20 carried IPv4, IPv6, TCP and UDP after a cold start with preconfigured network state. Removing one tag stopped traffic on that VLAN while the other kept working.
- **ARM64 and ARMv7** · Native packages cross-built for both targets. CLI and selected tests exercised with QEMU user-mode emulation.
- **Hardware testing welcome** · Wi-Fi adapters and LTE modems. Please include the device model, driver and Debian version in a [report](https://github.com/CrazyDuckLab/DuckOS/issues). Remove credentials and identifying network data first.

[Release details](docs/release-notes.md) · [Architecture](docs/architecture.md) · [Security](SECURITY.md) · [License](LICENSE)

## По-русски

**DuckOS** объединяет управление сетью, VPN, маршрутизацией и диагностикой в одной локальной панели. В простом режиме можно быстро проверить подключение. В полном режиме доступны интерфейсы, пиры, маршруты и правила. Для операций с подтверждением проверьте связь до сохранения изменений.

[Начать работу](docs/user/quick-start-ru.md) · [Скачать инструкцию со снимками экрана](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.0/DuckOS-guide-RU.html) · [Все сборки](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.0)
