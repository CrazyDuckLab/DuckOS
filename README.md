<p align="center">
  <img src="docs/assets/presentation/duckos-v1.png" width="100%" alt="DuckOS 1.0.4 for Debian 13">
</p>

<h1 align="center">DuckOS</h1>
<p align="center"><strong>A router for Debian 13</strong><br>Manage your network from a browser. The panel runs on the router and works without a cloud account.</p>

<p align="center">
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/duckos-v1.0.4-linux-amd64.tar.gz"><img src="docs/assets/presentation/amd64.svg" width="29%" alt="Download AMD64"></a>
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/duckos-v1.0.4-linux-arm64.tar.gz"><img src="docs/assets/presentation/arm64.svg" width="29%" alt="Download ARM64"></a>
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/duckos-v1.0.4-linux-armv7.tar.gz"><img src="docs/assets/presentation/armv7.svg" width="29%" alt="Download ARMv7"></a>
</p>
<p align="center">
  <a href="docs/install.md"><b>Install</b></a> &nbsp;·&nbsp;
  <a href="docs/user/updates-and-rollback.md"><b>Update an existing router</b></a> &nbsp;·&nbsp;
  <a href="docs/user/README.md">User guide</a> &nbsp;·&nbsp;
  <a href="https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.4">Release notes &amp; checksums</a> &nbsp;·&nbsp;
  <a href="README.ru.md">На русском</a>
</p>

A guest connects to your Wi-Fi. Their phone should get online, but it should never reach the office printer or the router’s control panel. With DuckOS you can put guests on a separate VLAN, check the address the phone received and review the firewall rules that keep the two networks apart.

Try it on a spare computer or a VM. Leave your current router in place and use one laptop on an isolated LAN until you have tested the new setup.

| What you want to do | Where to start | How to check it |
| --- | --- | --- |
| [Try a home router](docs/use-cases/home-gateway.md) | Give the WAN and LAN different subnets. Keep the test LAN away from your existing DHCP server | Renew the laptop’s lease, check its gateway and DNS, then open a website |
| [Separate guest devices](docs/user/lan-vlan.md) | Pass the guest VLAN tag through the switch and review [forwarding rules](docs/user/firewall.md) | From the guest network, try a website, the printer and the admin panel |
| [Connect two offices](docs/user/wireguard.md) | Include the remote LAN in each peer’s allowed addresses | Transfer a file between clients on opposite sides of the tunnel |
| [Choose an uplink](docs/use-cases/routing.md) | Decide which clients use the VPN and what happens if it drops | Compare traffic from two clients before and after a test outage |

[Move from another router](docs/use-cases/migration.md) · [Run on ARM](docs/use-cases/arm.md) · [Use a single network port](docs/use-cases/edge-node.md)

## Install DuckOS

On a **fresh Debian 13** machine with at least one network adapter, systemd, curl, CA certificates and console access, run this in Bash.

```bash
curl -fsSL https://raw.githubusercontent.com/CrazyDuckLab/DuckOS/main/get.sh | sudo bash
```

Check the hostname before you type `yes`. The [installer](https://github.com/CrazyDuckLab/DuckOS/blob/main/get.sh) selects AMD64, ARM64 or ARMv7, verifies the archive against a pinned SHA-256 and installs the required packages. DuckOS enables systemd-networkd and takes over startup for FRR and WireGuard. Use the [update guide](docs/user/updates-and-rollback.md) if DuckOS is already installed.

The installer leaves your LAN and WAN assignments up to you. To open the panel, run this on **your computer**, replacing the example SSH login and address.

```bash
ssh -N -L 8080:127.0.0.1:8080 user@192.0.2.10
```

Leave this terminal open, even if it stays blank. Visit [127.0.0.1:8080](http://127.0.0.1:8080) to [create the Owner account](docs/user/getting-started.md). If the panel asks for a token, read `/etc/duckos/api-token` privately on the router. Find the interface carrying SSH under **Full → Network → Interfaces** and keep it available for management.

[Download and verify the archive by hand](docs/install.md#manual-installation) · [Check the installation](docs/install.md#preflight-and-install)

## Interfaces and tunnels

Both routers show a recent WireGuard handshake, but the laptop at the other office is still unreachable. Check the interface addresses, the route back to your LAN and the forwarding rules on both routers. Then try the transfer again from the laptop.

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

Suppose you change a route over SSH and the session freezes. If the panel offered **Safe Apply**, leave the change unconfirmed. When the timer runs out, DuckOS tries to restore the previous settings. Reconnect and check the result in the journal. Check the transaction ID. An expired timer alone can’t tell you whether the rollback succeeded. If you still have access, test the new route from a second session before confirming.

## Updating an existing router

DuckOS 1.0.4 adds signed `.duck` packages on GitHub. The three `.tar.gz` downloads at the top are for fresh installations. On a running router, start by reading `/opt/duckos/current/VERSION`.

1. **Set up trust once.** Follow the [update and rollback guide](docs/user/updates-and-rollback.md) to verify `enable-updates.sh` and run it with the signed package that matches the **installed version and architecture**. This gives DuckOS a verified copy to return to.
2. **Update one release at a time.** Follow **v1.0.2 → v1.0.3 → v1.0.4** from your current version. Sign in as Owner, upload the next `.duck` in [Updates](http://127.0.0.1:8080/#/system/updates) through your SSH tunnel and confirm activation.
3. **Check each restart.** The older dashboard can report success as soon as the request is accepted. Sign in again and check the running version and commit before moving on. The 1.0.4 dashboard shows both on the Updates page.

[Safe Apply](docs/user/safe-apply.md) · [Recovery](docs/user/recovery.md)

## Tested paths

- **AMD64** · Two Debian 13 virtual machines, client traffic over WireGuard, BGP peering and VXLAN.
- **802.1Q** · Two isolated DuckOS instances on one Linux host. VLAN 10 and 20 carried IPv4, IPv6, TCP and UDP after a cold start with preconfigured network state. Removing one tag stopped traffic on that VLAN while the other kept working.
- **ARM64** · Fresh installation and service startup on a Debian 13 virtual machine.
- **ARMv7** · Cross-built package. CLI and selected tests ran under QEMU user-mode emulation.
- **Hardware testing welcome** · Wi-Fi adapters and LTE modems. Please include the device model, driver and Debian version in a [report](https://github.com/CrazyDuckLab/DuckOS/issues). Remove credentials and identifying network data first.

If you run DuckOS on your router, I’d appreciate a star on GitHub.

[Release details](docs/release-notes.md) · [Architecture](docs/architecture.md) · [Security](SECURITY.md) · [License](LICENSE)

## По-русски

[Обзор DuckOS на русском](README.ru.md) · [Установка и первый вход](docs/user/quick-start-ru.md) · [Руководство со снимками экрана](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/DuckOS-guide-RU.html) · [Скачать DuckOS](https://github.com/CrazyDuckLab/DuckOS/releases/latest)
