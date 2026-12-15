<p align="center">
  <img src="docs/assets/presentation/duckos-v1.png" width="100%" alt="DuckOS 1.0.1 for Debian 13">
</p>

<h1 align="center">Turn a Debian 13 machine into a router</h1>
<p align="center">Set up a guest VLAN, connect two offices over WireGuard or change a route from your browser. The panel runs on the router. You don’t need a cloud account.</p>

<p align="center">
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.1/duckos-v1.0.1-linux-amd64.tar.gz"><img src="docs/assets/presentation/amd64.svg" width="29%" alt="Download AMD64"></a>
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.1/duckos-v1.0.1-linux-arm64.tar.gz"><img src="docs/assets/presentation/arm64.svg" width="29%" alt="Download ARM64"></a>
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.1/duckos-v1.0.1-linux-armv7.tar.gz"><img src="docs/assets/presentation/armv7.svg" width="29%" alt="Download ARMv7"></a>
</p>
<p align="center">
  <a href="docs/install.md"><b>Install</b></a> &nbsp;·&nbsp;
  <a href="docs/user/README.md">User guide</a> &nbsp;·&nbsp;
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.1">Release notes &amp; checksums</a> &nbsp;·&nbsp;
  <a href="docs/user/quick-start-ru.md">На русском</a>
</p>

## Install DuckOS

On a **fresh Debian 13** machine with systemd, curl and console access, run this in Bash.

```bash
curl -fsSL https://raw.githubusercontent.com/CrazyDuckLab/DuckOS/main/get.sh | sudo bash
```

Check the hostname before you type `yes`. The [installer](get.sh) selects AMD64, ARM64 or ARMv7, verifies the archive against a pinned SHA-256 and installs the required packages. DuckOS enables systemd-networkd and takes over startup for FRR and WireGuard. Use the [update guide](docs/user/updates-and-rollback.md) if DuckOS is already installed.

The installer leaves your LAN and WAN assignments up to you. To open the panel, run this on **your computer**, replacing the example SSH login and address.

```bash
ssh -N -L 8080:127.0.0.1:8080 user@192.0.2.10
```

Keep the SSH session open. Visit [127.0.0.1:8080](http://127.0.0.1:8080) to [create the Owner account](docs/user/getting-started.md). Prefer to inspect the files first? [Download and verify the archive by hand](docs/install.md#manual-installation).

## Interfaces and tunnels

A tunnel can be up while a laptop on the far side is still unreachable. Check the addresses and link states here, then test the route from a client on each LAN.

[![DuckOS Full mode, showing a WAN, LAN, two VLANs, WireGuard and VXLAN](docs/assets/screenshots/interfaces.png)](docs/assets/screenshots/interfaces.png)

| You want to… | Start here |
| --- | --- |
| Split a local network | [LAN and VLAN](docs/user/lan-vlan.md) · Interfaces, addresses, DHCP and DNS |
| Connect two sites | [VPN](docs/user/wireguard.md) · WireGuard peers, Xray and external tunnel status |
| Choose a path for traffic | [Routing](docs/user/routing.md) · Multi-WAN, policy routes and FRR |
| Control bandwidth | [Full mode](docs/user/full-mode.md) · QoS plan preview, confirmation and rollback |
| Find out what changed | [Diagnostics](docs/user/doctor-and-diagnostics.md) · Observations, checks and recovery |

## Finding a device or setting

<table>
<tr><td width="50%"><a href="docs/assets/screenshots/devices.png"><img alt="Easy mode device list" src="docs/assets/screenshots/devices.png"></a></td><td width="50%"><a href="docs/assets/screenshots/search.png"><img alt="Search results for WireGuard" src="docs/assets/screenshots/search.png"></a></td></tr>
<tr><td><b>Easy mode</b><br>Find a device by name or address.</td><td><b>Jump to a setting</b><br>Press <kbd>Ctrl</kbd> + <kbd>K</kbd> or <kbd>⌘</kbd> + <kbd>K</kbd> and type a name.</td></tr>
</table>

Use the globe icon to switch between English, Russian, German and Spanish. These screenshots use sample data. [See the mobile layout and dark theme](docs/assets/screenshots/README.md).

## What if a change drops your connection?

Suppose you change a route over SSH and the session freezes. If the panel offered **Safe Apply**, leave the change unconfirmed. When the timer runs out, DuckOS tries to restore the previous settings. Reconnect and check the result in the journal. If you still have access, test the new route from another session before you confirm.

[Safe Apply](docs/user/safe-apply.md) · [Recovery](docs/user/recovery.md)

## Tested paths

- **AMD64** · Two Debian 13 virtual machines, client traffic over WireGuard, BGP peering and VXLAN.
- **802.1Q** · Two isolated DuckOS instances on one Linux host. VLAN 10 and 20 carried IPv4, IPv6, TCP and UDP after a cold start with preconfigured network state. Removing one tag stopped traffic on that VLAN while the other kept working.
- **ARM64** · Fresh installation and service startup on a Debian 13 virtual machine.
- **ARMv7** · Cross-built package. CLI and selected tests ran under QEMU user-mode emulation.
- **Hardware testing welcome** · Wi-Fi adapters and LTE modems. Please include the device model, driver and Debian version in a [report](https://github.com/CrazyDuckLab/DuckOS/issues). Remove credentials and identifying network data first.

[Release details](docs/release-notes.md) · [Architecture](docs/architecture.md) · [Security](SECURITY.md) · [License](LICENSE)

## По-русски

DuckOS превращает компьютер с Debian 13 в маршрутизатор. В браузере можно выделить отдельную сеть для гостей, связать два офиса через WireGuard и проверить, по какому маршруту идёт трафик.

Для установки на чистую Debian 13 [скопируйте команду](#install-duckos). Проверьте имя машины и введите `yes`. Установщик сам выберет сборку. Затем откройте панель через SSH и создайте учётную запись владельца. Назначить порты для интернета и локальной сети нужно отдельно.

[Инструкция на русском](docs/user/quick-start-ru.md) · [Руководство со снимками экрана](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.1/DuckOS-guide-RU.html) · [Скачать DuckOS](https://github.com/CrazyDuckLab/DuckOS/releases/latest)
